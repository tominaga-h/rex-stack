// Package screen draws full-screen terminal views in the colors of the
// person's Rex theme: a canvas of cells, a terminal that writes only the
// cells that change, a palette, easing and large digits.
package screen

import (
	"math"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tornikegomareli/rex-stack/internal/tui"
)

// Palette is the person's Rex theme. Only the background and the text come
// from the theme: a theme may draw all its colors in one hue, and views need
// hues that differ, so they are drawn in OKLCH from fixed hues.
type Palette struct {
	Bg, Fg                     RGB
	Dim, Faint, Line           RGB // text and borders that step back
	Panel, Raised              RGB // surfaces on the background
	Accent, Green, Yellow, Red RGB
	Blue, Violet, Orange, Pink RGB
	Cyan                       RGB
	Light                      bool
}

// LoadPalette asks the terminal for its colors. Call it before Open.
func LoadPalette() Palette {
	bg, fg := Hex("#16181d"), Hex("#d8dee9")
	if t, err := tui.ReadTerminal(); err == nil {
		bg, fg = Hex(t.Colors.Bg), Hex(t.Colors.Fg)
	}
	return PaletteOf(bg, fg)
}

// PaletteOf draws a palette from a background and a text color. On a light
// background the hues are darker, so they read as well.
func PaletteOf(bg, fg RGB) Palette {
	p := Palette{Bg: bg, Fg: fg}
	shift := 0.0
	if l, _, _ := bg.Lab(); l > 0.6 {
		shift, p.Light = -0.24, true
	}
	hue := func(l, c, h float64) RGB { return LCH(l+shift, c, h) }
	p.Accent = hue(0.8, 0.12, 195)
	p.Green = hue(0.8, 0.16, 150)
	p.Yellow = hue(0.84, 0.15, 82)
	p.Red = hue(0.7, 0.19, 25)
	p.Blue = hue(0.72, 0.14, 255)
	p.Violet = hue(0.72, 0.16, 295)
	p.Orange = hue(0.76, 0.16, 55)
	p.Pink = hue(0.74, 0.15, 350)
	p.Cyan = hue(0.82, 0.11, 210)
	p.Dim = fg.Mix(bg, 0.45)
	p.Faint = fg.Mix(bg, 0.68)
	p.Line = fg.Mix(bg, 0.82)
	p.Panel = bg.Mix(fg, 0.045)
	p.Raised = bg.Mix(fg, 0.1)
	return p
}

// Tick is the event Run sends handle on every frame, so a view can act on time,
// such as closing itself.
type Tick struct{}

// Run draws frame fps times a second, and after every key, click or resize,
// until handle returns true or the terminal closes.
func Run(fps int, bg RGB, frame func(c *Canvas, now time.Time), handle func(ev any) (done bool)) error {
	t, err := Open()
	if err != nil {
		return err
	}
	defer t.Close()
	events := make(chan any, 64)
	go t.Read(events)
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)
	tick := time.NewTicker(time.Second / time.Duration(max(1, fps)))
	defer tick.Stop()
	draw := func() {
		w, h := t.Size()
		c := NewCanvas(w, h, bg)
		frame(c, time.Now())
		t.Draw(c)
	}
	draw()
	for {
		select {
		case ev, ok := <-events:
			if !ok || handle(ev) {
				return nil
			}
			draw()
		case <-winch:
			draw()
		case <-tick.C:
			if handle(Tick{}) {
				return nil
			}
			draw()
		}
	}
}

// EaseOut is t from 0 to 1, fast at first and slow at the end.
func EaseOut(t float64) float64 {
	t = max(0, min(1, t))
	return 1 - math.Pow(1-t, 3)
}

// Since is the share of d that has passed since start, from 0 to 1, eased.
func Since(start time.Time, now time.Time, d time.Duration) float64 {
	return EaseOut(float64(now.Sub(start)) / float64(d))
}

// Large digits, 3 by 5 pixels each, drawn 3 rows tall in half blocks.
var glyphs = map[rune][5]string{
	'0': {"###", "#.#", "#.#", "#.#", "###"},
	'1': {".#.", "##.", ".#.", ".#.", "###"},
	'2': {"###", "..#", "###", "#..", "###"},
	'3': {"###", "..#", "###", "..#", "###"},
	'4': {"#.#", "#.#", "###", "..#", "..#"},
	'5': {"###", "#..", "###", "..#", "###"},
	'6': {"###", "#..", "###", "#.#", "###"},
	'7': {"###", "..#", "..#", "..#", "..#"},
	'8': {"###", "#.#", "###", "#.#", "###"},
	'9': {"###", "#.#", "###", "..#", "###"},
	'.': {".", ".", ".", ".", "#"},
	',': {".", ".", ".", "#", "#"},
	':': {".", "#", ".", "#", "."},
	'-': {"...", "...", "###", "...", "..."},
	' ': {"..", "..", "..", "..", ".."},
}

// BigWidth is the columns Big uses for s.
func BigWidth(s string) int {
	w := -1
	for _, r := range s {
		g, ok := glyphs[r]
		if !ok {
			g = glyphs[' ']
		}
		w += len(g[0]) + 1
	}
	return max(0, w)
}

// Big draws s in large digits from x, y, colored along ramp from left to right.
// Characters it has no glyph for are blank.
func (c *Canvas) Big(x, y int, s string, ramp []RGB) {
	total := float64(max(1, BigWidth(s)))
	at := 0
	for _, r := range s {
		g, ok := glyphs[r]
		if !ok {
			g = glyphs[' ']
		}
		for col := range len(g[0]) {
			st := Fg(Along(ramp, float64(at+col)/total)).Strong()
			for row := range 3 {
				top := g[row*2][col] == '#'
				bottom := row*2+1 < 5 && g[row*2+1][col] == '#'
				switch {
				case top && bottom:
					c.Set(x+at+col, y+row, '█', st)
				case top:
					c.Set(x+at+col, y+row, '▀', st)
				case bottom:
					c.Set(x+at+col, y+row, '▄', st)
				}
			}
		}
		at += len(g[0]) + 1
	}
}

// Bar draws a bar w cells wide, filled to share in eighths of a cell, on a
// dotted track.
func (c *Canvas) Bar(x, y, w int, share float64, fill, track RGB) {
	eighths := int(math.Round(max(0, min(1, share)) * float64(w*8)))
	for i := range w {
		switch n := eighths - i*8; {
		case n >= 8:
			c.Set(x+i, y, '█', Fg(fill))
		case n > 0:
			c.Set(x+i, y, []rune("▏▎▍▌▋▊▉")[n-1], Fg(fill))
		default:
			c.Set(x+i, y, '·', Fg(track))
		}
	}
}
