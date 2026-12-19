package undo

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/tornikegomareli/rex-stack/internal/screen"
)

// history is the pane that lists the commands Agent Undo stopped, and brings
// files back.
type history struct {
	p       screen.Palette
	born    time.Time
	entries []Entry
	seen    map[string]time.Time // when each entry first showed, for its entrance
	sel     int
	top     int
	loaded  time.Time
	// The restore that runs, or ran last.
	restoring string
	restored  int
	result    *Result
	resultErr error
	resultAt  time.Time
	confirm   string // the entry whose copy d asks to delete
	toast     string
	toastAt   time.Time
	// shown are the large numbers as drawn, which glide to their values.
	shown map[string]float64
	last  time.Time
}

// Show runs the history pane until the person closes it.
func Show() error {
	h := &history{p: screen.LoadPalette(), born: time.Now(), seen: map[string]time.Time{}, shown: map[string]float64{}}
	h.reload()
	return screen.Run(30, h.p.Bg, h.draw, h.handle)
}

func (h *history) reload() {
	var sel string
	if h.sel < len(h.entries) {
		sel = h.entries[h.sel].ID
	}
	h.entries = List()
	h.loaded = time.Now()
	for i, e := range h.entries {
		if _, ok := h.seen[e.ID]; !ok {
			h.seen[e.ID] = time.Now()
			if time.Since(h.born) < time.Second {
				h.seen[e.ID] = h.born.Add(time.Duration(i) * 60 * time.Millisecond)
			}
		}
		if e.ID == sel {
			h.sel = i
		}
	}
	h.sel = min(h.sel, max(0, len(h.entries)-1))
}

func (h *history) handle(ev any) bool {
	k, ok := ev.(screen.Key)
	if !ok {
		if c, ok := ev.(screen.Click); ok {
			switch c.Button {
			case 64:
				h.move(-1)
			case 65:
				h.move(1)
			}
		}
		return false
	}
	if h.confirm != "" {
		if k == "y" {
			if err := Delete(h.confirm); err == nil {
				h.say("The copy is deleted.")
			}
			h.reload()
		}
		h.confirm = ""
		return false
	}
	switch k {
	case "q", "esc", "ctrl+c":
		return true
	case "down", "j":
		h.move(1)
	case "up", "k":
		h.move(-1)
	case "enter", "u":
		h.restore()
	case "d":
		if h.sel < len(h.entries) && h.entries[h.sel].Kept {
			h.confirm = h.entries[h.sel].ID
		}
	}
	return false
}

func (h *history) move(d int) {
	h.sel = max(0, min(len(h.entries)-1, h.sel+d))
}

func (h *history) say(s string) { h.toast, h.toastAt = s, time.Now() }

// restore brings back the selected entry's copy, in the background.
func (h *history) restore() {
	if h.sel >= len(h.entries) || h.restoring != "" {
		return
	}
	e := h.entries[h.sel]
	if !e.Kept {
		h.say("No copy was kept of this one.")
		return
	}
	h.restoring, h.restored, h.result, h.resultErr = e.ID, 0, nil, nil
	start := time.Now()
	go func() {
		res, err := Restore(&e, func(n int) { h.restored = n })
		// Let the bar fill, so the person sees it happen.
		time.Sleep(max(0, 900*time.Millisecond-time.Since(start)))
		h.result, h.resultErr, h.resultAt = &res, err, time.Now()
		h.restoring = ""
		h.reload()
	}()
}

// ---- drawing ----

func (h *history) draw(c *screen.Canvas, now time.Time) {
	if now.Sub(h.loaded) > time.Second && h.restoring == "" {
		h.reload()
	}
	p := h.p
	w := c.W
	pad := 2
	pulse := 0.5 + 0.5*math.Sin(float64(now.Sub(h.born).Milliseconds())/400)

	// Header.
	c.Text(pad, 1, "●", screen.Fg(p.Green.Mix(c.Bg, 0.45*(1-pulse))))
	c.Text(pad+2, 1, "AGENT UNDO", screen.Fg(p.Fg).Strong())
	kept, bytes := 0, int64(0)
	for _, e := range h.entries {
		if e.Kept && e.Restored.IsZero() {
			kept++
			bytes += e.Bytes
		}
	}
	note := "no copies"
	if kept > 0 {
		note = fmt.Sprintf("%d %s · %s", kept, plural(kept, "copy"), size(float64(bytes)))
		note = strings.Replace(note, "copys", "copies", 1)
	}
	c.Right(w-pad, 1, note, screen.Fg(p.Dim))
	ramp := []screen.RGB{p.Green, p.Cyan, p.Blue}
	for x := 0; x < w; x++ {
		f := float64(x) / float64(max(1, w-1))
		wave := 0.5 + 0.5*math.Sin(f*7-float64(now.Sub(h.born).Milliseconds())/500)
		col := screen.Along(ramp, f).Mix(c.Bg, 0.55-0.35*wave)
		c.Set(x, 2, '━', screen.Fg(col))
	}

	if len(h.entries) == 0 {
		h.drawEmpty(c, now)
		h.drawKeys(c, now)
		return
	}

	// Large numbers: what can come back, and what was refused.
	listY := 4
	if c.H >= 24 && c.W >= 44 {
		h.drawHero(c, pad, 4, now)
		listY = 10
	}
	// The list: three lines and a gap per entry.
	const rowH = 4
	listH := c.H - listY - 3
	visible := max(1, listH/rowH)
	if h.sel < h.top {
		h.top = h.sel
	}
	if h.sel >= h.top+visible {
		h.top = h.sel - visible + 1
	}
	for i := h.top; i < min(len(h.entries), h.top+visible); i++ {
		h.drawEntry(c, h.entries[i], i == h.sel, pad, listY+(i-h.top)*rowH, w-2*pad, now)
	}
	if more := len(h.entries) - (h.top + visible); more > 0 {
		c.Right(w-pad, c.H-4, fmt.Sprintf("%d more ↓", more), screen.Fg(p.Faint))
	}
	h.drawKeys(c, now)
}

func (h *history) drawEntry(c *screen.Canvas, e Entry, selected bool, x, y, w int, now time.Time) {
	p := h.p
	appear := screen.Since(h.seen[e.ID], now, 450*time.Millisecond)
	// A new entry slides in from the right.
	x += int(math.Round((1 - appear) * 6))
	if selected {
		c.Fill(x-1, y, w+2, 3, p.Panel)
		c.Set(x-2, y, '▌', screen.Fg(p.Accent))
		c.Set(x-2, y+1, '▌', screen.Fg(p.Accent))
		c.Set(x-2, y+2, '▌', screen.Fg(p.Accent))
	}
	status, col := h.status(e)
	c.Text(x, y, ago(e.Decided, now)+" · "+e.Agent, screen.Fg(p.Dim))
	c.Right(x+w, y, status, screen.Fg(col).Strong())
	c.Right(x+w-runewidth.StringWidth(status)-1, y, "●", screen.Fg(col))

	cmd := strings.ReplaceAll(e.Command, "\n", " ")
	cmdSt := screen.Fg(p.Fg).Strong()
	if e.Decision == "deny" {
		cmdSt = screen.Fg(p.Dim)
	}
	c.Text(x, y+1, cmd, cmdSt, w)

	// The third line: what it destroyed, or the restore as it runs.
	switch {
	case h.restoring == e.ID:
		share := 0.0
		if e.Files > 0 {
			share = float64(h.restored) / float64(e.Files)
		}
		label := fmt.Sprintf("Bringing back %s of %s files", comma(h.restored), comma(e.Files))
		c.Text(x, y+2, label, screen.Fg(p.Green))
		bx := x + runewidth.StringWidth(label) + 2
		c.Bar(bx, y+2, max(4, x+w-bx), max(share, 0.08), p.Green, p.Line)
	case h.result != nil && h.resultAt.Add(4*time.Second).After(now) && selected:
		if h.resultErr != nil {
			c.Text(x, y+2, "✕ "+h.resultErr.Error(), screen.Fg(p.Red), w)
			break
		}
		msg := fmt.Sprintf("✓ %s %s back in place", comma(h.result.Restored), plural(h.result.Restored, "file"))
		if h.result.Kept > 0 {
			msg += fmt.Sprintf(" · %s newer %s left as they are", comma(h.result.Kept), plural(h.result.Kept, "file"))
		}
		flash := 1 - screen.Since(h.resultAt, now, 1200*time.Millisecond)
		c.Text(x, y+2, msg, screen.Fg(p.Green.Mix(p.Fg, 0.3*flash)).Strong(), w)
	default:
		n := c.Text(x, y+2, h.detail(e), screen.Fg(p.Dim), w-18)
		if bw := min(16, w-n-2); bw >= 6 && e.Bytes > 0 {
			h.strip(c, x+w-bw, y+2, bw, e)
		}
	}
	if h.confirm == e.ID {
		q := " Delete this copy? y / n "
		c.Text(x+w-runewidth.StringWidth(q), y+2, q, screen.Fg(c.Bg).On(p.Red).Strong())
	}
	c.Fade(screen.Rect{X: 0, Y: y, W: c.W, H: 3}, 1-appear)
}

// drawHero draws the totals in large digits. Each glides to its new value, so a
// restore moves files from one number to the other before your eyes.
func (h *history) drawHero(c *screen.Canvas, x, y int, now time.Time) {
	p := h.p
	var files, back, refused float64
	var bytes float64
	for _, e := range h.entries {
		switch {
		case e.Kept && e.Restored.IsZero():
			files += float64(e.Files)
			bytes += float64(e.Bytes)
		case !e.Restored.IsZero():
			back += float64(e.Files)
		}
		if e.Decision == "deny" {
			refused++
		}
	}
	if h.restoring != "" {
		// The files come back one by one while the restore runs.
		files -= float64(h.restored)
		back += float64(h.restored)
	}
	dt := now.Sub(h.last).Seconds()
	if h.last.IsZero() {
		dt = 0
	}
	h.last = now
	glide := func(key string, to float64) float64 {
		v := h.shown[key]
		v += (to - v) * min(1, dt*6)
		if math.Abs(to-v) < 0.01 {
			v = to
		}
		h.shown[key] = v
		return v
	}
	sz, unit := sizeParts(glide("bytes", bytes))
	stats := []stat{
		{value: comma(int(math.Round(glide("files", files)))), label: "TO BRING BACK", ramp: []screen.RGB{p.Green, p.Cyan}},
		{value: sz, label: unit, ramp: []screen.RGB{p.Cyan, p.Blue}},
		{value: comma(int(math.Round(glide("back", back)))), label: "BROUGHT BACK", ramp: []screen.RGB{p.Blue, p.Violet}},
		{value: comma(int(math.Round(glide("refused", refused)))), label: "REFUSED", ramp: []screen.RGB{p.Red, p.Orange}},
	}
	for _, s := range stats {
		w := max(screen.BigWidth(s.value), runewidth.StringWidth(s.label))
		if x+w > c.W-2 {
			break
		}
		c.Big(x, y, s.value, s.ramp)
		c.Text(x, y+3, s.label, screen.Fg(p.Dim))
		x += w + 4
	}
}

// strip draws an entry's targets as one bar, a color for each, as long as its
// share of the bytes.
func (h *history) strip(c *screen.Canvas, x, y, w int, e Entry) {
	p := h.p
	hues := []screen.RGB{p.Cyan, p.Violet, p.Blue, p.Green, p.Pink}
	at := 0.0
	for i, t := range e.Targets {
		col := hues[i%len(hues)]
		if t.Uncommitted > 0 {
			col = p.Yellow
		}
		if e.Decision == "deny" {
			col = col.Mix(c.Bg, 0.55)
		}
		share := float64(t.Bytes) / float64(max(1, e.Bytes)) * float64(w)
		for j := int(math.Round(at)); j < int(math.Round(at+share)) && j < w; j++ {
			c.Set(x+j, y, '▬', screen.Fg(col))
		}
		at += share
	}
	for j := int(math.Round(at)); j < w; j++ {
		c.Set(x+j, y, '▬', screen.Fg(p.Line))
	}
}

func (h *history) status(e Entry) (string, screen.RGB) {
	p := h.p
	switch {
	case !e.Restored.IsZero():
		return "restored", p.Blue
	case e.Decision == "deny":
		return "refused", p.Red
	case e.Kept && e.Decision == "ask":
		return "copy kept · Claude asked", p.Yellow
	case e.Kept:
		return "copy kept", p.Green
	default:
		return "allowed", p.Dim
	}
}

// detail says what the command destroyed, in one line.
func (h *history) detail(e Entry) string {
	var parts []string
	if len(e.Targets) > 0 {
		parts = append(parts, comma(e.Files)+" "+plural(e.Files, "file"), size(float64(e.Bytes)))
	}
	if e.Uncommitted > 0 {
		parts = append(parts, fmt.Sprintf("%d uncommitted", e.Uncommitted))
	}
	if !e.Undoable {
		parts = append(parts, "cannot be undone")
	}
	parts = append(parts, "in "+filepath.Base(e.Project))
	return strings.Join(parts, " · ")
}

func (h *history) drawEmpty(c *screen.Canvas, now time.Time) {
	p := h.p
	appear := screen.Since(h.born, now, 600*time.Millisecond)
	cy := max(5, c.H/2-4)
	shield := []string{
		"  ▄▄▄▄▄▄▄  ",
		" █       █ ",
		" █   ✓   █ ",
		"  █     █  ",
		"    ▀▀▀    ",
	}
	for i, line := range shield {
		c.Center(0, cy+i, c.W, line, screen.Fg(screen.Along([]screen.RGB{p.Green, p.Cyan}, float64(i)/4)))
	}
	c.Center(0, cy+6, c.W, "Nothing is lost yet", screen.Fg(p.Fg).Strong())
	c.Center(0, cy+7, c.W, "When an agent destroys files, you decide here,", screen.Fg(p.Dim))
	c.Center(0, cy+8, c.W, "and a copy brings them back.", screen.Fg(p.Dim))
	c.Fade(screen.Rect{X: 0, Y: cy, W: c.W, H: 9}, 1-appear)
}

func (h *history) drawKeys(c *screen.Canvas, now time.Time) {
	p := h.p
	y := c.H - 2
	for x := 0; x < c.W; x++ {
		c.Set(x, y-1, '─', screen.Fg(p.Line))
	}
	if h.toast != "" && now.Sub(h.toastAt) < 3*time.Second {
		c.Text(2, y, h.toast, screen.Fg(p.Fg))
		return
	}
	x := 2
	for _, k := range [][2]string{{"⏎", "bring back"}, {"d", "delete copy"}, {"↑↓", "move"}, {"q", "close"}} {
		x += c.Text(x, y, k[0], screen.Fg(p.Fg).Strong())
		x += c.Text(x, y, " "+k[1]+"   ", screen.Fg(p.Dim))
	}
}

// ago says how long ago t was, in a few characters.
func ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 48*time.Hour:
		return "yesterday"
	}
	return t.Format("2 Jan 15:04")
}
