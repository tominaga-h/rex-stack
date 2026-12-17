package tui

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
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

// most is the longest side of a picture, in pixels. Rex scales it down to the
// space it gets, and a larger one only takes longer to send.
const most = 1600

// chromes are the browsers that draw HTML and SVG pages, in the order tried.
var chromes = []string{
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
	"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
}

// Pixels makes a picture ready for the Image component of a TUI. It draws an
// HTML or SVG page width x height CSS pixels in headless Chrome, or decodes a
// PNG, JPEG, GIF or WebP file. It saves the pixels as RGBA, after the width
// and height as two little-endian uint32s, and returns the file's path. The
// file is named by the source's path, time and size, so the second call for
// the same picture finds it.
func Pixels(src string, width, height int) (string, error) {
	src, err := filepath.Abs(src)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	if width <= 0 || height <= 0 {
		width, height = 1280, 800
	}
	key := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d\x00%d\x00%d", src, info.ModTime().UnixNano(), info.Size(), width, height))
	dir := filepath.Join(os.TempDir(), "rexstack-tui")
	out := filepath.Join(dir, fmt.Sprintf("%x.rgba", key[:12]))
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	var img image.Image
	switch strings.ToLower(filepath.Ext(src)) {
	case ".html", ".htm", ".svg":
		img, err = page(src, width, height)
	default:
		img, err = decode(src)
	}
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(rgba(img))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return out, os.Rename(f.Name(), out)
}

// Cell returns the size of a cell of the terminal in pixels, or 0 and 0 when
// the terminal does not report it.
func Cell() (int, int) {
	f, err := os.Open("/dev/tty")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return 0, 0
	}
	return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
}

func decode(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s is not a PNG, JPEG, GIF or WebP picture, nor an HTML or SVG page", filepath.Base(path))
	}
	return img, nil
}

// page draws an HTML or SVG page in headless Chrome, at twice its CSS size so
// that text stays sharp when Rex scales it down.
func page(src string, width, height int) (image.Image, error) {
	chrome := ""
	for _, c := range chromes {
		if _, err := os.Stat(c); err == nil {
			chrome = c
			break
		}
	}
	if chrome == "" {
		return nil, errors.New("drawing an HTML or SVG page needs Google Chrome, Chromium, Brave or Edge")
	}
	dir, err := os.MkdirTemp("", "rexstack-chrome-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	shot := filepath.Join(dir, "page.png")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless", "--hide-scrollbars", "--no-first-run", "--no-default-browser-check",
		"--user-data-dir="+dir,
		"--force-device-scale-factor=2",
		fmt.Sprintf("--window-size=%d,%d", width, height),
		// Lets the page's scripts run, such as one that draws a diagram.
		"--virtual-time-budget=5000",
		"--screenshot="+shot,
		(&url.URL{Scheme: "file", Path: src}).String())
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

// rgba scales a picture down to most pixels on its longer side, and returns
// its header and pixels.
func rgba(img image.Image) []byte {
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
	out := make([]byte, 8, 8+len(dst.Pix))
	binary.LittleEndian.PutUint32(out, uint32(w))
	binary.LittleEndian.PutUint32(out[4:], uint32(h))
	return append(out, dst.Pix...)
}
