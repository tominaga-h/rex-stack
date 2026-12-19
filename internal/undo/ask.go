package undo

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/tornikegomareli/rex-stack/internal/screen"
)

// pendingDir holds the reports that wait for the person's answer.
func pendingDir() string { return filepath.Join(Root(), "pending") }

func pendingReport(id string) string { return filepath.Join(pendingDir(), id+".json") }
func pendingAnswer(id string) string { return filepath.Join(pendingDir(), id+".answer") }

// writePending saves a report for the pane that asks about it.
func writePending(r Report) error {
	if err := os.MkdirAll(pendingDir(), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(pendingReport(r.ID), data, 0o600)
}

// answer writes the decision the hook waits for.
func answer(id, decision string) {
	tmp := pendingAnswer(id) + ".tmp"
	if os.WriteFile(tmp, []byte(decision), 0o600) == nil {
		os.Rename(tmp, pendingAnswer(id))
	}
}

// asker is the pane that shows what a command destroys and asks about it.
type asker struct {
	r       Report
	p       screen.Palette
	born    time.Time
	hot     screen.RGB // the level's color
	ramp    []screen.RGB
	buttons []button
	focus   int
	// After a choice: what happens, and when it is done.
	chosen   string
	chosenAt time.Time
	copied   int
	doneAt   time.Time
	err      error
}

type button struct {
	key, label, decision string
	x, y, w              int
}

// Ask runs the pane for the report with the id, and writes the person's
// answer. Closing the pane without a choice refuses the command.
func Ask(id string) error {
	data, err := os.ReadFile(pendingReport(id))
	if err != nil {
		return err
	}
	var r Report
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	a := &asker{r: r, p: screen.LoadPalette(), born: time.Now()}
	a.hot, a.ramp = a.p.Orange, []screen.RGB{a.p.Orange, a.p.Yellow}
	if r.Level == "danger" {
		a.hot, a.ramp = a.p.Red, []screen.RGB{a.p.Red, a.p.Orange}
	}
	if r.Undoable {
		a.buttons = []button{
			{key: "⏎", label: "Keep a copy and allow", decision: "copy"},
			{key: "a", label: "Allow", decision: "allow"},
			{key: "esc", label: "Refuse", decision: "deny"},
		}
	} else {
		a.buttons = []button{
			{key: "⏎", label: "Refuse", decision: "deny"},
			{key: "a", label: "Allow anyway", decision: "allow"},
		}
	}
	defer func() {
		if a.chosen == "" {
			a.decide("deny")
		}
	}()
	bg := a.p.Bg.Mix(a.hot, 0.035)
	return screen.Run(30, bg, a.draw, a.handle)
}

func (a *asker) handle(ev any) bool {
	if !a.doneAt.IsZero() && time.Since(a.doneAt) > 1100*time.Millisecond {
		return true
	}
	if a.chosen != "" {
		return false
	}
	switch e := ev.(type) {
	case screen.Key:
		switch e {
		case "enter":
			a.choose(a.buttons[a.focus].decision)
		case "esc", "q", "ctrl+c":
			a.choose("deny")
		case "a":
			a.choose("allow")
		case "c":
			if a.r.Undoable {
				a.choose("copy")
			}
		case "left", "shift+tab":
			a.focus = (a.focus + len(a.buttons) - 1) % len(a.buttons)
		case "right", "tab":
			a.focus = (a.focus + 1) % len(a.buttons)
		}
	case screen.Click:
		for _, b := range a.buttons {
			if e.Button == 0 && e.Y == b.y && e.X >= b.x && e.X < b.x+b.w {
				a.choose(b.decision)
			}
		}
	}
	return false
}

// choose acts on a decision. A copy is made before the command may run.
func (a *asker) choose(decision string) {
	a.chosen, a.chosenAt = decision, time.Now()
	go func() {
		if decision == "copy" {
			a.err = Keep(a.r, func(n int) { a.copied = n })
			if a.err != nil {
				// No copy, no command: the person asked for one.
				decision = "deny"
			}
		}
		a.decide(decision)
		// Let the result show for a moment.
		time.Sleep(max(0, 600*time.Millisecond-time.Since(a.chosenAt)))
		a.doneAt = time.Now()
	}()
}

func (a *asker) decide(decision string) {
	Save(Entry{Report: a.r, Decision: decision, Decided: time.Now(), Kept: decision == "copy"})
	answer(a.r.ID, decision)
}

// ---- drawing ----

func (a *asker) draw(c *screen.Canvas, now time.Time) {
	p := a.p
	t := now.Sub(a.born)
	w := c.W
	pad := max(2, min(5, w/20))
	inner := w - 2*pad
	pulse := 0.5 + 0.5*math.Sin(float64(t.Milliseconds())/260)
	border := p.Line.Mix(a.hot, 0.55+0.35*pulse)
	c.Box(screen.Rect{X: 0, Y: 0, W: w, H: c.H}, screen.Fg(border), "", screen.Style{}, "", screen.Style{})

	y := 1
	// Header: a pulsing mark, the name, and who asks.
	dot := a.hot.Mix(c.Bg, 0.5*(1-pulse))
	c.Text(pad, y, "●", screen.Fg(dot))
	c.Text(pad+2, y, "AGENT UNDO", screen.Fg(p.Fg).Strong())
	c.Right(w-pad, y, a.r.Agent+" · "+a.r.Time.Format("15:04"), screen.Fg(p.Dim))
	y++
	// A line that shimmers from the level's color.
	for x := 1; x < w-1; x++ {
		f := float64(x) / float64(w)
		wave := 0.5 + 0.5*math.Sin(f*9-float64(t.Milliseconds())/300)
		c.Set(x, y, '━', screen.Fg(p.Line.Mix(a.hot, 0.25+0.55*wave*screen.Since(a.born, now, 600*time.Millisecond))))
	}
	y += 2

	// What the agent wants to do.
	c.Text(pad, y, a.title(), screen.Fg(p.Fg).Strong(), inner-20)
	level := "CAN BE UNDONE"
	levelCol := p.Green
	if !a.r.Undoable {
		level, levelCol = "CANNOT BE UNDONE", p.Red
	}
	c.Right(w-pad, y, " "+level+" ", screen.Fg(c.Bg).On(levelCol).Strong())
	y += 2

	// The command, on a panel.
	lines := wrap("$ "+a.r.Command, inner-4, 3)
	c.Fill(pad, y, inner, len(lines)+2, p.Panel.Mix(a.hot, 0.06))
	for i, l := range lines {
		st := screen.Fg(p.Fg)
		if i == 0 {
			c.Text(pad+2, y+1, "$", screen.Fg(a.hot).Strong())
			l = strings.TrimPrefix(l, "$")
			c.Text(pad+3, y+1+i, l, st)
			continue
		}
		c.Text(pad+2, y+1+i, l, st)
	}
	y += len(lines) + 3

	// Large numbers that count up.
	grow := screen.Since(a.born, now, 900*time.Millisecond)
	stats := a.stats(grow)
	if bigFits(stats, inner) && c.H >= 30 {
		x := pad
		gap := (inner - statsWidth(stats)) / max(1, len(stats)-1)
		gap = min(gap, 8)
		for i, s := range stats {
			ramp := a.ramp
			if s.ramp != nil {
				ramp = s.ramp
			}
			c.Big(x, y, s.value, ramp)
			c.Text(x, y+3, s.label, screen.Fg(p.Dim))
			x += max(screen.BigWidth(s.value), runewidth.StringWidth(s.label)) + gap
			_ = i
		}
		y += 5
	} else {
		x := pad
		for _, s := range stats {
			x += c.Text(x, y, s.value+" ", screen.Fg(a.hot).Strong())
			x += c.Text(x, y, s.label+"   ", screen.Fg(p.Dim))
		}
		y += 2
	}

	// What it destroys.
	bottom := c.H - 4
	reasons := a.r.Reasons
	reasonRows := min(len(reasons), 3)
	listEnd := bottom - reasonRows - 1
	if reasonRows > 0 {
		listEnd--
	}
	y = a.drawTargets(c, pad, y, inner, listEnd, now)
	if listEnd-y >= 7 {
		a.drawMap(c, screen.Rect{X: pad, Y: y + 1, W: inner, H: listEnd - y - 1}, now)
	}

	// Why it is dangerous.
	ry := bottom - reasonRows - 1
	for i := range reasonRows {
		c.Text(pad, ry+i, "▲", screen.Fg(p.Red))
		c.Text(pad+2, ry+i, reasons[i], screen.Fg(p.Fg), inner-2)
	}

	a.drawActions(c, pad, c.H-3, inner, now)
	// Everything appears over the first moments.
	c.Fade(screen.Rect{X: 1, Y: 3, W: w - 2, H: c.H - 4}, 1-screen.Since(a.born, now, 350*time.Millisecond))
}

type stat struct {
	value, label string
	ramp         []screen.RGB
}

func (a *asker) stats(grow float64) []stat {
	p := a.p
	files := fmt.Sprintf("%s", comma(int(float64(a.r.Files)*grow)))
	if a.r.More {
		files += "+"
	}
	size, unit := sizeParts(float64(a.r.Bytes) * grow)
	out := []stat{}
	if len(a.r.Targets) > 0 {
		label := "FILES"
		if a.r.Files == 1 {
			label = "FILE"
		}
		out = append(out, stat{value: files, label: label})
		out = append(out, stat{value: size, label: unit})
	}
	if len(a.r.Targets) > 0 {
		ramp := []screen.RGB{p.Yellow, p.Orange}
		if a.r.Uncommitted == 0 {
			ramp = []screen.RGB{p.Green, p.Cyan}
		}
		out = append(out, stat{value: comma(int(math.Round(float64(a.r.Uncommitted) * grow))), label: "UNCOMMITTED", ramp: ramp})
	}
	if len(out) == 0 {
		out = append(out, stat{value: "!", label: "NOT IN FILES"})
	}
	return out
}

func statsWidth(stats []stat) int {
	w := 0
	for _, s := range stats {
		w += max(screen.BigWidth(s.value), runewidth.StringWidth(s.label))
	}
	return w
}

func bigFits(stats []stat, w int) bool {
	for _, s := range stats {
		for _, r := range s.value {
			if !strings.ContainsRune("0123456789.,- ", r) {
				return false
			}
		}
	}
	return statsWidth(stats)+4*(len(stats)-1) <= w
}

// drawTargets lists what the command destroys: the targets, or what is in a
// lone folder.
func (a *asker) drawTargets(c *screen.Canvas, x, y, w, end int, now time.Time) int {
	p := a.p
	if len(a.r.Targets) == 0 || y+2 > end {
		return y
	}
	type row struct {
		name   string
		bytes  int64
		files  int
		badge  string
		badgeC screen.RGB
	}
	var rows []row
	heading := "WHAT IT DESTROYS"
	if len(a.r.Targets) == 1 && len(a.r.Targets[0].Largest) > 1 {
		t := a.r.Targets[0]
		heading = "INSIDE " + strings.ToUpper(a.short(t.Path)) + "/"
		for _, part := range t.Largest {
			name := part.Name
			if part.IsDir {
				name += "/"
			}
			r := row{name: name, bytes: part.Bytes, files: part.Files}
			if part.Uncommitted > 0 {
				r.badge, r.badgeC = fmt.Sprintf("%d uncommitted", part.Uncommitted), p.Yellow
			}
			rows = append(rows, r)
		}
	} else {
		for _, t := range a.r.Targets {
			name := a.short(t.Path)
			if t.IsDir {
				name += "/"
			}
			r := row{name: name, bytes: t.Bytes, files: t.Files}
			switch {
			case t.Danger != "":
				r.badge, r.badgeC = "danger", p.Red
			case t.Outside:
				r.badge, r.badgeC = "outside the project", p.Red
			case t.Uncommitted > 0:
				r.badge, r.badgeC = fmt.Sprintf("%d uncommitted", t.Uncommitted), p.Yellow
			case t.Ignored:
				r.badge, r.badgeC = "ignored by git", p.Dim
			case t.Tracked > 0:
				r.badge, r.badgeC = "saved in git", p.Green
			}
			rows = append(rows, r)
		}
	}
	c.Text(x, y, heading, screen.Fg(p.Faint).Strong())
	y += 2
	var most int64 = 1
	for _, r := range rows {
		most = max(most, r.bytes)
	}
	nameW := 0
	for _, r := range rows {
		nameW = max(nameW, runewidth.StringWidth(r.name))
	}
	nameW = min(nameW, w/3)
	shown := min(len(rows), end-y)
	if shown < len(rows) {
		shown = max(0, shown-1)
	}
	for i := range shown {
		r := rows[i]
		appear := screen.Since(a.born.Add(time.Duration(120+70*i)*time.Millisecond), now, 500*time.Millisecond)
		c.Text(x, y, r.name, screen.Fg(p.Fg), nameW)
		sz := size(float64(r.bytes))
		files := comma(r.files) + " " + plural(r.files, "file")
		right := fmt.Sprintf("%8s  %11s", sz, files)
		badgeW := 0
		if r.badge != "" {
			badgeW = runewidth.StringWidth(r.badge) + 4
		}
		barX := x + nameW + 2
		barW := w - nameW - 2 - runewidth.StringWidth(right) - 2 - badgeW
		if barW >= 6 {
			share := float64(r.bytes) / float64(most) * appear
			for j := range barW {
				col := screen.Along(a.ramp, float64(j)/float64(barW))
				if float64(j) < share*float64(barW) {
					c.Bar(barX+j, y, 1, min(1, share*float64(barW)-float64(j)), col, p.Line)
				} else {
					c.Set(barX+j, y, '·', screen.Fg(p.Line))
				}
			}
		}
		c.Text(x+w-badgeW-runewidth.StringWidth(right), y, right, screen.Fg(p.Dim))
		if r.badge != "" {
			c.Text(x+w-badgeW+2, y, "●", screen.Fg(r.badgeC))
			c.Text(x+w-badgeW+4, y, r.badge, screen.Fg(r.badgeC), badgeW-4)
		}
		c.Fade(screen.Rect{X: x, Y: y, W: w, H: 1}, 1-appear)
		y++
	}
	if shown < len(rows) {
		c.Text(x, y, fmt.Sprintf("+ %d more", len(rows)-shown), screen.Fg(p.Faint))
		y++
	}
	return y
}

// drawMap draws what the command destroys as a treemap: an area for each thing,
// as large as its share of the bytes, in the color of its target's state.
func (a *asker) drawMap(c *screen.Canvas, r screen.Rect, now time.Time) {
	p := a.p
	type piece struct {
		name        string
		bytes       int64
		group       int
		uncommitted int
	}
	var pieces []piece
	for gi, t := range a.r.Targets {
		if !t.IsDir || len(t.Largest) == 0 {
			pieces = append(pieces, piece{filepath.Base(t.Path), t.Bytes, gi, t.Uncommitted})
			continue
		}
		var shown int64
		for _, part := range t.Largest {
			name := part.Name
			if part.IsDir {
				name += "/"
			}
			pieces = append(pieces, piece{name, part.Bytes, gi, part.Uncommitted})
			shown += part.Bytes
		}
		if rest := t.Bytes - shown; rest > 0 {
			pieces = append(pieces, piece{"more in " + filepath.Base(t.Path) + "/", rest, gi, 0})
		}
	}
	if len(pieces) == 0 {
		return
	}
	// Small things keep a tile large enough to see.
	var total int64
	for _, pc := range pieces {
		total += pc.bytes
	}
	weights := make([]float64, len(pieces))
	for i, pc := range pieces {
		weights[i] = max(float64(pc.bytes), float64(total)*0.035, 1)
	}
	hues := []screen.RGB{p.Cyan, p.Violet, p.Blue, p.Green, p.Pink}
	// One target's parts each get a hue; several targets get one hue each.
	colorOf := func(pc piece, k int) screen.RGB {
		t := a.r.Targets[pc.group]
		switch {
		case t.Danger != "" || t.Outside:
			return p.Red
		case pc.uncommitted > 0:
			return p.Yellow
		case t.Ignored:
			return p.Blue.Mix(p.Dim, 0.65)
		case len(a.r.Targets) == 1:
			return hues[k%len(hues)]
		}
		return hues[pc.group%len(hues)]
	}
	c.Text(r.X, r.Y, "MAP", screen.Fg(p.Faint).Strong())
	c.Right(r.X+r.W, r.Y, "area shows size", screen.Fg(p.Faint))
	r.Y, r.H = r.Y+2, r.H-2
	for k, tile := range screen.Treemap(r, weights) {
		if tile.W < 1 || tile.H < 1 {
			continue
		}
		pc := pieces[tile.Index]
		base := colorOf(pc, tile.Index)
		appear := screen.Since(a.born.Add(time.Duration(250+45*k)*time.Millisecond), now, 550*time.Millisecond)
		fill := base.Mix(c.Bg, 0.5+0.08*float64(k%3)).Mix(c.Bg, 1-appear)
		// A one-cell gap at the right and the bottom keeps tiles apart.
		w, h := max(1, tile.W-1), max(1, tile.H)
		if tile.Y+tile.H < r.Y+r.H {
			h = max(1, tile.H-1)
		}
		// Lighter at the top, for depth.
		for j := range h {
			c.Fill(tile.X, tile.Y+j, w, 1, fill.Mix(base, 0.18*(1-float64(j)/float64(max(1, h-1)))).Mix(c.Bg, 1-appear))
		}
		fill = fill.Mix(base, 0.18)
		label := screen.Fg(p.Fg.Mix(c.Bg, 1-appear)).Strong().On(fill)
		if w >= 4 {
			c.Text(tile.X+1, tile.Y, pc.name, label, w-2)
		}
		if w >= 8 && h >= 2 {
			c.Text(tile.X+1, tile.Y+1, size(float64(pc.bytes)), screen.Fg(p.Fg.Mix(fill, 0.45)).On(fill), w-2)
		}
	}
}

// short names a path for the list: from the project when it is in it.
func (a *asker) short(path string) string {
	if rel, err := filepath.Rel(a.r.Project, path); err == nil && !strings.HasPrefix(rel, "..") && rel != "." {
		return rel
	}
	return tilde(path)
}

// drawActions draws the buttons, or what happens after a choice.
func (a *asker) drawActions(c *screen.Canvas, x, y, w int, now time.Time) {
	p := a.p
	if a.chosen != "" {
		a.drawOutcome(c, x, y, w, now)
		return
	}
	bx := x
	for i := range a.buttons {
		b := &a.buttons[i]
		text := " " + b.key + "  " + b.label + " "
		b.x, b.y, b.w = bx, y, runewidth.StringWidth(text)+2
		fill, st := p.Raised, screen.Fg(p.Fg)
		if i == a.focus {
			glow := 0.85 + 0.15*math.Sin(float64(now.Sub(a.born).Milliseconds())/220)
			fill = a.hot
			if b.decision == "copy" {
				fill = p.Green
			}
			fill = fill.Mix(c.Bg, 1-glow)
			st = screen.Fg(c.Bg).Strong()
		}
		c.Fill(bx, y, b.w, 1, fill)
		c.Text(bx+1, y, text, st.On(fill))
		bx += b.w + 2
	}
}

// title says what the agent wants to do, as "Claude wants to delete docs/".
func (a *asker) title() string {
	if len(a.r.Findings) == 0 {
		return a.r.Agent + " wants to run this"
	}
	f := a.r.Findings[0]
	verb, rest, _ := strings.Cut(f.Verb, " ")
	words := []string{a.r.Agent, "wants to", strings.TrimSuffix(verb, "s")}
	if rest != "" {
		words = append(words, rest)
	}
	var names []string
	for _, t := range a.r.Targets {
		if t.Git {
			continue
		}
		name := a.short(t.Path)
		if t.IsDir {
			name += "/"
		}
		names = append(names, name)
	}
	switch {
	case f.Git != nil:
		words = append(words, filepath.Base(a.r.Project))
	case len(names) == 1:
		words = append(words, names[0])
	case len(names) == 2:
		words = append(words, names[0], "and", names[1])
	case len(names) > 2:
		words = append(words, names[0]+",", names[1], fmt.Sprintf("and %d more", len(names)-2))
	}
	return strings.Join(words, " ")
}

func (a *asker) drawOutcome(c *screen.Canvas, x, y, w int, now time.Time) {
	p := a.p
	switch {
	case a.err != nil:
		c.Text(x, y, "✕ No copy could be made, so the command is refused: "+a.err.Error(), screen.Fg(p.Red), w)
	case a.chosen == "copy" && a.doneAt.IsZero():
		share := 1.0
		if a.r.Files > 0 {
			share = float64(a.copied) / float64(a.r.Files)
		}
		share = max(share, screen.Since(a.chosenAt, now, 500*time.Millisecond)*0.9)
		c.Text(x, y, "Keeping a copy", screen.Fg(p.Fg))
		c.Bar(x+16, y, max(4, w-30), share, p.Green, p.Line)
		c.Right(x+w, y, comma(a.copied)+" "+plural(a.copied, "file"), screen.Fg(p.Dim))
	case a.chosen == "copy":
		c.Text(x, y, "✓", screen.Fg(p.Green).Strong())
		c.Text(x+2, y, "A copy is kept. ", screen.Fg(p.Fg).Strong())
		c.Text(x+18, y, "Bring it back any time from Agent Undo.", screen.Fg(p.Dim), w-18)
	case a.chosen == "allow":
		c.Text(x, y, "Allowed, with no copy.", screen.Fg(p.Fg))
	default:
		c.Text(x, y, "✕", screen.Fg(p.Red).Strong())
		c.Text(x+2, y, "Refused. "+a.r.Agent+" is told not to run it.", screen.Fg(p.Fg).Strong(), w-2)
	}
}

func firstVerb(r Report) string {
	if len(r.Findings) == 0 {
		return "delete"
	}
	return r.Findings[0].Verb
}

func wrap(s string, w, most int) []string {
	var out []string
	for len(s) > 0 && len(out) < most {
		if runewidth.StringWidth(s) <= w {
			out = append(out, s)
			break
		}
		cut := runewidth.Truncate(s, w, "")
		if len(out) == most-1 {
			cut = runewidth.Truncate(s, w, "…")
			out = append(out, cut)
			break
		}
		out = append(out, cut)
		s = s[len(cut):]
	}
	return out
}

func comma(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// sizeParts splits a size into a number and its unit, for large digits.
func sizeParts(b float64) (string, string) {
	units := []string{"BYTES", "KB", "MB", "GB", "TB"}
	i := 0
	for b >= 1000 && i < len(units)-1 {
		b /= 1000
		i++
	}
	if i == 0 || b >= 100 {
		return fmt.Sprintf("%.0f", b), units[i]
	}
	return fmt.Sprintf("%.1f", b), units[i]
}

func size(b float64) string {
	v, u := sizeParts(b)
	if u == "BYTES" {
		return v + " B"
	}
	return v + " " + u
}
