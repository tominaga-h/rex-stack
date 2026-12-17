package tui

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"text/template"
	"time"

	"golang.org/x/sys/unix"
)

//go:embed rex.css
var sheet string

var sheetTemplate = template.Must(template.New("rex.css").Parse(sheet))

// Colors are the colors of a TUI and of the pages it shows. The background
// and the text are the Rex theme's. A theme may draw all its colors in one
// hue, so the hues are fixed: they are the monitor's.
type Colors struct {
	Scheme string `json:"scheme"` // dark or light
	Bg     string `json:"bg"`
	Fg     string `json:"fg"`
	Dim    string `json:"dim"`    // text that steps back
	Faint  string `json:"faint"`  // hints
	Line   string `json:"line"`   // borders and rules
	Panel  string `json:"panel"`  // a surface on the background
	Raised string `json:"raised"` // a surface on a panel, such as a button
	Accent string `json:"accent"`
	Green  string `json:"green"`
	Yellow string `json:"yellow"`
	Red    string `json:"red"`
	Blue   string `json:"blue"`
	Violet string `json:"violet"`
	Orange string `json:"orange"`
	Pink   string `json:"pink"`
}

// The hues, from OKLCH, for a dark background and for a light one: accent,
// green, yellow, red, blue, violet, orange and pink.
var (
	darkHues  = [8]string{"#44d6d6", "#66da85", "#fbc044", "#f66d67", "#65a7fa", "#b296ff", "#fd923e", "#f080b8"}
	lightHues = [8]string{"#038586", "#008c3f", "#a4780e", "#a21921", "#195daa", "#6b4cae", "#a05000", "#9e366f"}
)

// colorsOf makes the colors from the theme's background and text.
func colorsOf(bg, fg string) Colors {
	b, f := parseHex(bg), parseHex(fg)
	scheme, h := "dark", darkHues
	if luminance(b) > 0.25 {
		scheme, h = "light", lightHues
	}
	return Colors{
		Scheme: scheme, Bg: bg, Fg: fg,
		Dim: mix(f, b, 0.42), Faint: mix(f, b, 0.62), Line: mix(f, b, 0.82),
		Panel: mix(b, f, 0.045), Raised: mix(b, f, 0.1),
		Accent: h[0], Green: h[1], Yellow: h[2], Red: h[3], Blue: h[4], Violet: h[5], Orange: h[6], Pink: h[7],
	}
}

// Terminal is what a TUI knows of the terminal that it runs in.
type Terminal struct {
	Cell   [2]int `json:"cell"` // a cell's width and height in pixels, or 0 and 0
	Colors Colors `json:"colors"`
	Sheet  string `json:"sheet"` // the style sheet of pages
}

// ReadTerminal asks the terminal of this process for the size of its cells
// and for its colors, and writes the style sheet of pages in these colors.
// When the terminal does not answer, the colors are the last TUI's. It reads
// the answers from the terminal, so it must run before anything else reads
// the terminal's input.
func ReadTerminal() (Terminal, error) {
	t := Terminal{Sheet: SheetPath(), Colors: lastColors()}
	if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
		defer tty.Close()
		if ws, err := unix.IoctlGetWinsize(int(tty.Fd()), unix.TIOCGWINSZ); err == nil && ws.Col > 0 && ws.Row > 0 {
			t.Cell = [2]int{int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)}
		}
		if bg, fg, ok := askColors(tty); ok {
			t.Colors = colorsOf(bg, fg)
		}
	}
	return t, writeSheet(t.Colors)
}

// The answers to OSC 11 and OSC 10, the background and the text colors.
var colorAnswer = regexp.MustCompile(`\x1b\]1([01]);rgb:([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})`)

// askColors asks the terminal for its background and text colors. It asks for
// the device attributes last: every terminal answers that, so its answer ends
// the wait, also in a terminal that does not answer the colors.
func askColors(tty *os.File) (bg, fg string, ok bool) {
	fd := int(tty.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		return "", "", false
	}
	raw := *old
	raw.Lflag &^= unix.ECHO | unix.ICANON
	// A read returns after a tenth of a second with nothing.
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 0, 1
	if unix.IoctlSetTermios(fd, unix.TIOCSETA, &raw) != nil {
		return "", "", false
	}
	defer unix.IoctlSetTermios(fd, unix.TIOCSETA, old)
	if _, err := tty.WriteString("\x1b]11;?\x1b\\\x1b]10;?\x1b\\\x1b[c"); err != nil {
		return "", "", false
	}
	var got []byte
	buf := make([]byte, 256)
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		n, _ := tty.Read(buf)
		got = append(got, buf[:n]...)
		if i := bytes.Index(got, []byte("\x1b[?")); i >= 0 && bytes.IndexByte(got[i:], 'c') > 0 {
			break
		}
	}
	bg, fg = colorsIn(got)
	return bg, fg, bg != "" && fg != ""
}

// colorsIn finds the background and the text colors in a terminal's answers,
// as #rrggbb.
func colorsIn(answers []byte) (bg, fg string) {
	for _, m := range colorAnswer.FindAllSubmatch(answers, -1) {
		c := "#"
		for _, part := range m[2:] {
			v, _ := strconv.ParseUint(string(part), 16, 32)
			c += fmt.Sprintf("%02x", v*255/(1<<(4*len(part))-1))
		}
		if m[1][0] == '1' {
			bg = c
		} else {
			fg = c
		}
	}
	return bg, fg
}

// lastColors are the colors of the last TUI, or the default colors before
// the first.
func lastColors() Colors {
	var c Colors
	if b, err := os.ReadFile(filepath.Join(stateDir(), "colors.json")); err == nil && json.Unmarshal(b, &c) == nil && c.Accent != "" {
		return c
	}
	return colorsOf("#16181d", "#d8dee9")
}

// ensureSheet writes the style sheet in the last TUI's colors, for pages drawn
// outside a TUI.
func ensureSheet() error {
	return writeSheet(lastColors())
}

// SheetPath is where the style sheet of pages is. Pages link it by this path.
func SheetPath() string {
	return filepath.Join(stateDir(), "rex.css")
}

func stateDir() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "rex-stack", "tui")
}

// writeSheet writes the style sheet in the colors. It leaves the file as it
// is when nothing changed, so pictures drawn with it stay valid.
func writeSheet(c Colors) error {
	var b bytes.Buffer
	data := struct {
		Colors
		Path string
	}{c, SheetPath()}
	if err := sheetTemplate.Execute(&b, data); err != nil {
		return err
	}
	path := SheetPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if j, err := json.Marshal(c); err == nil {
		writeFile(filepath.Join(stateDir(), "colors.json"), j)
	}
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b.Bytes()) {
		return nil
	}
	return writeFile(path, b.Bytes())
}

type rgb [3]float64

func parseHex(s string) rgb {
	if len(s) != 7 || s[0] != '#' {
		return rgb{}
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return rgb{}
	}
	return rgb{float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)}
}

// mix blends a toward b by t, and returns it as #rrggbb.
func mix(a, b rgb, t float64) string {
	out := "#"
	for i := range a {
		out += strconv.FormatUint(uint64(math.Round(a[i]+(b[i]-a[i])*t))|0x100, 16)[1:]
	}
	return out
}

// luminance is a color's relative luminance, from 0 for black to 1 for white.
func luminance(c rgb) float64 {
	lin := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c[0]) + 0.7152*lin(c[1]) + 0.0722*lin(c[2])
}
