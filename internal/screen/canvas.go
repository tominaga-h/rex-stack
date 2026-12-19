package screen

import "github.com/mattn/go-runewidth"

// Style is how a cell looks. Without a background, a cell shows the
// terminal's own, which matches the theme exactly.
type Style struct {
	fg    RGB
	bg    RGB
	hasBg bool
	bold  bool
}

// Fg is a style with the text color c.
func Fg(c RGB) Style { return Style{fg: c} }

// On gives the style the background bg.
func (s Style) On(bg RGB) Style { s.bg, s.hasBg = bg, true; return s }

// Strong makes the style bold.
func (s Style) Strong() Style { s.bold = true; return s }

// Cell is one character on the screen and how it looks.
type Cell struct {
	ch rune // 0 for the second column of a wide rune
	st Style
}

// Rect is an area of the screen, in cells.
type Rect struct{ X, Y, W, H int }

// Inset is the area inside a one-cell border.
func (r Rect) Inset() Rect { return Rect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2} }

// Canvas is the screen as a grid of cells. Every part of a view draws on it,
// and Term.Draw turns it into text with 24-bit colors.
type Canvas struct {
	W, H  int
	cells []Cell
	Bg    RGB
}

// NewCanvas returns a blank canvas of w by h cells on the background bg.
func NewCanvas(w, h int, bg RGB) *Canvas {
	c := &Canvas{W: w, H: h, cells: make([]Cell, w*h), Bg: bg}
	c.Clear()
	return c
}

// Clear blanks every cell, so a canvas can draw the next frame.
func (c *Canvas) Clear() {
	for i := range c.cells {
		c.cells[i] = Cell{ch: ' '}
	}
}

func (c *Canvas) at(x, y int) *Cell {
	if x < 0 || y < 0 || x >= c.W || y >= c.H {
		return nil
	}
	return &c.cells[y*c.W+x]
}

// Set puts one rune at x, y. A cell with a background keeps it when the new
// style has none, so text can be written on a filled area.
func (c *Canvas) Set(x, y int, ch rune, st Style) {
	if p := c.at(x, y); p != nil {
		if !st.hasBg && p.st.hasBg {
			st.bg, st.hasBg = p.st.bg, true
		}
		p.ch, p.st = ch, st
	}
}

// Text writes s from x on line y, cut at the right edge or at limit columns,
// and returns the columns it used.
func (c *Canvas) Text(x, y int, s string, st Style, limit ...int) int {
	end := c.W
	if len(limit) > 0 {
		end = min(end, x+limit[0])
	}
	start := x
	for _, r := range s {
		w := runewidth.RuneWidth(r)
		if w == 0 {
			continue
		}
		if x+w > end {
			// The last column that fits shows that the text goes on.
			if end-start > 1 {
				c.Set(min(x, end-1), y, '…', st)
				x = max(x, min(x+1, end))
			}
			break
		}
		c.Set(x, y, r, st)
		if w == 2 {
			c.Set(x+1, y, 0, st)
		}
		x += w
	}
	return x - start
}

// Right writes s so that it ends at column end.
func (c *Canvas) Right(end, y int, s string, st Style) int {
	w := runewidth.StringWidth(s)
	c.Text(end-w, y, s, st)
	return w
}

// Center writes s centered in the w columns from x.
func (c *Canvas) Center(x, y, w int, s string, st Style) {
	c.Text(x+max(0, (w-runewidth.StringWidth(s))/2), y, s, st, w)
}

// Fill paints an area with the background bg.
func (c *Canvas) Fill(x, y, w, h int, bg RGB) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			if p := c.at(i, j); p != nil {
				p.ch, p.st = ' ', Style{bg: bg, hasBg: true}
			}
		}
	}
}

// Tint gives cells in a row a background, keeping their text.
func (c *Canvas) Tint(x, y, w int, bg RGB) {
	for i := x; i < x+w; i++ {
		if p := c.at(i, y); p != nil {
			p.st.bg, p.st.hasBg = bg, true
		}
	}
}

// Fade moves the colors in r toward the background by t, so a part can
// appear or step back.
func (c *Canvas) Fade(r Rect, t float64) {
	if t <= 0 {
		return
	}
	for y := max(0, r.Y); y < min(c.H, r.Y+r.H); y++ {
		for x := max(0, r.X); x < min(c.W, r.X+r.W); x++ {
			p := &c.cells[y*c.W+x]
			p.st.fg = p.st.fg.Mix(c.Bg, t)
			if p.st.hasBg {
				p.st.bg = p.st.bg.Mix(c.Bg, t)
			}
		}
	}
}

// Box draws a frame with rounded corners. title goes in the top border at the
// left, and note at the right.
func (c *Canvas) Box(r Rect, border Style, title string, titleSt Style, note string, noteSt Style) {
	if r.W < 2 || r.H < 2 {
		return
	}
	for i := r.X + 1; i < r.X+r.W-1; i++ {
		c.Set(i, r.Y, '─', border)
		c.Set(i, r.Y+r.H-1, '─', border)
	}
	for j := r.Y + 1; j < r.Y+r.H-1; j++ {
		c.Set(r.X, j, '│', border)
		c.Set(r.X+r.W-1, j, '│', border)
	}
	c.Set(r.X, r.Y, '╭', border)
	c.Set(r.X+r.W-1, r.Y, '╮', border)
	c.Set(r.X, r.Y+r.H-1, '╰', border)
	c.Set(r.X+r.W-1, r.Y+r.H-1, '╯', border)
	if title != "" {
		c.Text(r.X+2, r.Y, " "+title+" ", titleSt, r.W-4)
	}
	if note != "" {
		nw := runewidth.StringWidth(note) + 2
		if nw < r.W-6 {
			c.Text(r.X+r.W-2-nw, r.Y, " "+note+" ", noteSt)
		}
	}
}
