package tui

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/sys/unix"
)

// most is the longest side of a picture, in pixels. Rex scales a picture
// down to the space it gets, and a larger one only takes longer to send.
const most = 1600

// chromes are the browsers that draw pages, in the order tried.
var chromes = []string{
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
	"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
}

// kind is what a picture's file holds, by its extension.
type kind int

const (
	unknown kind = iota
	photo        // a PNG, JPEG, GIF or WebP file
	page         // an HTML page
	vector       // an SVG drawing
	diagram      // a Mermaid diagram
)

func kindOf(src string) kind {
	switch strings.ToLower(filepath.Ext(src)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return photo
	case ".html", ".htm":
		return page
	case ".svg":
		return vector
	case ".mmd", ".mermaid":
		return diagram
	}
	return unknown
}

// CheckPicture says why a picture can't be drawn, or returns nil.
func CheckPicture(src string) error {
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("%s: no such file", src)
	}
	k := kindOf(src)
	if k == unknown {
		return fmt.Errorf("%s is no picture: give a PNG, JPEG, GIF or WebP file, an HTML or SVG page, or a Mermaid diagram (.mmd)", filepath.Base(src))
	}
	if k != photo && chrome() == "" {
		return errors.New("drawing HTML, SVG and Mermaid needs Google Chrome, Chromium, Brave or Edge")
	}
	if k == diagram {
		if _, err := mermaidJS(); err != nil {
			return err
		}
	}
	return nil
}

// Pixels makes a picture ready for the Image component of a TUI. Chrome draws
// an HTML page width x height CSS pixels (1280 x 800 by default), and an SVG
// drawing or a Mermaid diagram in that space (1600 x 1600 by default) with
// its clear edges cut off. A PNG, JPEG, GIF or WebP file is decoded. Pixels
// saves the pixels as RGBA, after the width and height as two little-endian
// uint32s, and returns the file's path. The file is named by the source's
// path, time, size and colors, so the second call for a picture finds it.
func Pixels(src string, width, height int) (string, error) {
	src, err := filepath.Abs(src)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	k := kindOf(src)
	width, height = sizeOf(k, width, height)
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%d\x00%d\x00%d\x00", src, info.ModTime().UnixNano(), info.Size(), width, height)
	if k != photo {
		// The page may link the style sheet, whose colors follow the theme.
		css, _ := os.ReadFile(SheetPath())
		h.Write(css)
	}
	dir := filepath.Join(os.TempDir(), "rexstack-tui")
	out := filepath.Join(dir, fmt.Sprintf("%x.rgba", h.Sum(nil)[:12]))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// rexstack tui open starts the pictures before the pane asks for them, so
	// the second to ask waits for the first, and finds the pixels made.
	if lock, err := os.OpenFile(out+".lock", os.O_CREATE|os.O_RDWR, 0o644); err == nil {
		defer lock.Close()
		unix.Flock(int(lock.Fd()), unix.LOCK_EX)
	}
	if _, err := os.Stat(out); err == nil {
		now := time.Now()
		os.Chtimes(out, now, now)
		return out, nil
	}
	img, err := drawPicture(src, k, width, height)
	if err != nil {
		return "", err
	}
	clean(dir)
	pix := scale(img)
	b := make([]byte, 8, 8+len(pix.Pix))
	binary.LittleEndian.PutUint32(b, uint32(pix.Rect.Dx()))
	binary.LittleEndian.PutUint32(b[4:], uint32(pix.Rect.Dy()))
	return out, writeFile(out, append(b, pix.Pix...))
}

// Render draws a picture as Pixels does, and saves it as a PNG, so that the
// agent can look at it before the person does.
func Render(src string, width, height int) (string, error) {
	src, err := filepath.Abs(src)
	if err != nil {
		return "", err
	}
	if err := CheckPicture(src); err != nil {
		return "", err
	}
	if err := ensureSheet(); err != nil {
		return "", err
	}
	k := kindOf(src)
	width, height = sizeOf(k, width, height)
	img, err := drawPicture(src, k, width, height)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(os.TempDir(), "rexstack-tui", "render")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	out := filepath.Join(dir, strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))+".png")
	// On the background of the pane, as the person sees it.
	flat := image.NewNRGBA(img.Bounds())
	bg := parseHex(lastColors().Bg)
	draw.Draw(flat, flat.Bounds(), image.NewUniform(color.NRGBA{uint8(bg[0]), uint8(bg[1]), uint8(bg[2]), 255}), image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	err = png.Encode(f, scale(flat))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return out, err
}

func sizeOf(k kind, width, height int) (int, int) {
	switch {
	case width > 0 && height > 0:
		return width, height
	case k == vector || k == diagram:
		return 1600, 1600
	}
	return 1280, 800
}

func drawPicture(src string, k kind, width, height int) (image.Image, error) {
	switch k {
	case photo:
		return decode(src)
	case page:
		// A page with the style sheet has a clear background, so that it sits
		// on the pane's own; other pages have a browser's white one.
		b, err := os.ReadFile(src)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(string(b), "rex.css") {
			return shoot(src, width, height, false)
		}
		img, err := shoot(src, width, height, true)
		if err != nil {
			return nil, err
		}
		return trim(img), nil
	case vector:
		img, err := shoot(src, width, height, true)
		if err != nil {
			return nil, err
		}
		return trim(img), nil
	case diagram:
		return drawDiagram(src, width, height)
	}
	return nil, CheckPicture(src)
}

func decode(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s is no PNG, JPEG, GIF or WebP picture", filepath.Base(path))
	}
	return img, nil
}

func chrome() string {
	for _, c := range chromes {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// shoot draws a page in headless Chrome, at twice its CSS size so that text
// stays sharp when Rex scales it down. clear draws it on a clear background
// in place of white, for drawings that have none.
func shoot(src string, width, height int, clear bool) (image.Image, error) {
	browser := chrome()
	if browser == "" {
		return nil, errors.New("drawing HTML, SVG and Mermaid needs Google Chrome, Chromium, Brave or Edge")
	}
	dir, err := os.MkdirTemp("", "rexstack-chrome-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	shot := filepath.Join(dir, "page.png")
	args := []string{
		"--headless", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
		"--user-data-dir=" + dir,
		"--force-device-scale-factor=2",
		fmt.Sprintf("--window-size=%d,%d", width, height),
		// Lets the page's scripts run, such as one that draws a diagram.
		"--virtual-time-budget=5000",
		"--screenshot=" + shot,
	}
	if clear {
		args = append(args, "--default-background-color=00000000")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, append(args, fileURL(src))...)
	if b, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("Chrome could not draw %s: %v: %s", filepath.Base(src), err, strings.TrimSpace(string(b)))
	}
	f, err := os.Open(shot)
	if err != nil {
		return nil, fmt.Errorf("Chrome drew nothing for %s", filepath.Base(src))
	}
	defer f.Close()
	return png.Decode(f)
}

func fileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// diagramPage draws a Mermaid diagram in the colors of the style sheet: it
// takes only the sheet's variables, because Mermaid's own classes have names
// such as label, which the sheet styles. A diagram that Mermaid can't read
// shows Mermaid's message in its place.
const diagramPage = `<!doctype html>
<html><head><meta charset="utf-8">
<style>
%s
html, body { margin: 0; background: transparent; }
body { padding: 24px; }
.problem { max-width: 1000px; color: var(--red); font: 600 18px/1.5 var(--mono); white-space: pre-wrap; }
</style>
<script src="%s"></script>
</head><body>
<div class="mermaid">%s</div>
<script>
(async () => {
  const css = getComputedStyle(document.documentElement);
  const v = (name) => css.getPropertyValue("--" + name).trim();
  const dark = v("scheme") !== "light";
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: "strict",
    theme: "base",
    fontFamily: v("sans"),
    themeVariables: {
      darkMode: dark, background: v("bg"), fontFamily: v("sans"), fontSize: "17px",
      primaryColor: v("raised"), primaryTextColor: v("fg"), primaryBorderColor: v("accent"),
      secondaryColor: v("panel"), secondaryTextColor: v("fg"), secondaryBorderColor: v("line"),
      tertiaryColor: v("panel"), tertiaryTextColor: v("fg"), tertiaryBorderColor: v("line"),
      mainBkg: v("raised"), nodeBorder: v("accent"), textColor: v("fg"), titleColor: v("fg"),
      lineColor: v("dim"), edgeLabelBackground: v("bg"),
      clusterBkg: v("panel"), clusterBorder: v("line"),
      noteBkgColor: v("panel"), noteBorderColor: v("yellow"), noteTextColor: v("fg"),
      actorBkg: v("raised"), actorBorder: v("accent"), actorTextColor: v("fg"), actorLineColor: v("line"),
      signalColor: v("dim"), signalTextColor: v("fg"),
      labelBoxBkgColor: v("raised"), labelBoxBorderColor: v("line"), labelTextColor: v("fg"), loopTextColor: v("fg"),
      activationBkgColor: v("panel"), activationBorderColor: v("accent"), sequenceNumberColor: v("bg"),
      pie1: v("accent"), pie2: v("violet"), pie3: v("yellow"), pie4: v("pink"),
      pie5: v("blue"), pie6: v("green"), pie7: v("orange"), pie8: v("red"),
      pieStrokeColor: v("bg"), pieOuterStrokeColor: v("line"), pieTitleTextColor: v("fg"), pieSectionTextColor: v("bg"),
    },
    themeCSS: ".node rect, .cluster rect { rx: 10px; ry: 10px; } .edgeLabel, .edgeLabel p { color: " + v("dim") + "; }",
    flowchart: { curve: "basis", padding: 18, nodeSpacing: 44, rankSpacing: 60 },
    sequence: { mirrorActors: false, actorMargin: 64 },
  });
  const el = document.querySelector(".mermaid");
  try {
    await mermaid.run({ nodes: [el] });
  } catch (e) {
    el.className = "problem";
    el.textContent = "This diagram has a mistake.\n\n" + (e && e.message ? e.message : e);
  }
})();
</script>
</body></html>
`

// drawDiagram draws a Mermaid diagram, with the Mermaid that rex-stack has.
func drawDiagram(src string, width, height int) (image.Image, error) {
	text, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	js, err := mermaidJS()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "rexstack-diagram-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	wrapper := filepath.Join(dir, "diagram.html")
	doc := fmt.Sprintf(diagramPage, sheetVariables(), fileURL(js), html.EscapeString(string(text)))
	if err := os.WriteFile(wrapper, []byte(doc), 0o644); err != nil {
		return nil, err
	}
	img, err := shoot(wrapper, width, height, true)
	if err != nil {
		return nil, err
	}
	return trim(img), nil
}

// sheetVariables is the :root rule of the style sheet, which holds its colors
// and fonts, or the default colors' rule when the sheet is not written yet.
func sheetVariables() string {
	b, err := os.ReadFile(SheetPath())
	if err != nil {
		var w strings.Builder
		sheetTemplate.Execute(&w, struct {
			Colors
			Path string
		}{colorsOf("#16181d", "#d8dee9"), SheetPath()})
		b = []byte(w.String())
	}
	s := string(b)
	start := strings.Index(s, ":root {")
	end := strings.Index(s[max(start, 0):], "}")
	if start < 0 || end < 0 {
		return ""
	}
	return s[start : start+end+1]
}

// mermaidJS is the path of the Mermaid that rex-stack has, in the vendor
// folder beside app.ts.
func mermaidJS() (string, error) {
	dir, err := appDir()
	if err != nil {
		return "", err
	}
	js := filepath.Join(dir, "vendor", "mermaid.min.js")
	if _, err := os.Stat(js); err != nil {
		return "", fmt.Errorf("drawing a Mermaid diagram needs %s, which rex-stack has: update the plugin", js)
	}
	return js, nil
}

// trim cuts the clear edges off a picture, and keeps a margin.
func trim(img image.Image) image.Image {
	n, ok := img.(*image.NRGBA)
	if !ok {
		n = image.NewNRGBA(img.Bounds())
		draw.Draw(n, n.Bounds(), img, img.Bounds().Min, draw.Src)
	}
	b := n.Bounds()
	x0, y0, x1, y1 := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := n.Pix[(y-b.Min.Y)*n.Stride:]
		for x := 0; x < b.Dx(); x++ {
			if row[x*4+3] != 0 {
				x0, x1 = min(x0, b.Min.X+x), max(x1, b.Min.X+x+1)
				y0, y1 = min(y0, y), max(y1, y+1)
			}
		}
	}
	if x1 <= x0 {
		return n
	}
	const margin = 32
	return n.SubImage(image.Rect(x0-margin, y0-margin, x1+margin, y1+margin).Intersect(b))
}

// scale scales a picture down to most pixels on its longer side.
func scale(img image.Image) *image.NRGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if s := max(w, h); s > most {
		w, h = max(1, w*most/s), max(1, h*most/s)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	} else {
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	}
	return dst
}

// writeFile writes a file whole, so that a reader never finds half of it.
func writeFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "*.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// clean deletes the pictures that no TUI used for a week.
func clean(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && time.Since(info.ModTime()) > 7*24*time.Hour {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
