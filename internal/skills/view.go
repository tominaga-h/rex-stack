package skills

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"github.com/tornikegomareli/rex-stack/internal/screen"
)

// The orders of the list while nothing is searched.
var orders = []string{"most used", "recent", "a – z", "largest"}

// picker is the pane that lists an agent's skills and sends the chosen ones
// to its prompt.
type picker struct {
	p      screen.Palette
	born   time.Time
	target Target
	agent  Agent
	all    []Skill
	usage  map[string]Use
	most   int // the most uses of one skill
	counts chan map[string]Use

	query    string
	list     []match
	sel      int
	top      int
	picked   []string
	preview  bool
	scroll   int
	bodies   map[string]string
	order    int
	sortedAt time.Time // when ctrl+s last changed the order, which shows it a moment
	changed  time.Time // when the list last changed, for its entrance
	pickedAt map[string]time.Time

	shown map[string]float64 // the large numbers as drawn, which count up at the start
	last  time.Time
	stats bool // the large numbers are on screen

	// Where draw last put the list and the preview, so a click can find what
	// it hit.
	listY, rowH, previewY int

	sending bool
	sent    chan error
	sentAt  time.Time
	toast   string
	toastAt time.Time
}

// match is a skill in the list, and the letters of its name the search found.
type match struct {
	i     int
	score int
	marks []bool
}

// Show runs the pane for the agent in block until the person sends skills or
// closes it.
func Show(block string) error {
	t, _ := Detect(block)
	agent := t.Agent
	if agent == "" {
		agent = Claude
	}
	home, _ := os.UserHomeDir()
	v := &picker{
		p: screen.LoadPalette(), born: time.Now(), target: t, agent: agent,
		all: Find(agent, t.Cwd, home), bodies: map[string]string{}, shown: map[string]float64{},
		pickedAt: map[string]time.Time{},
	}
	if agent == Claude {
		v.setUsage(Usage(agent, home, stateDir()))
	} else {
		// Reading Codex's or pi's sessions the first time takes a few seconds.
		v.counts = make(chan map[string]Use, 1)
		go func() { v.counts <- Usage(agent, home, stateDir()) }()
	}
	v.refilter()
	return screen.Run(30, v.p.Bg, v.draw, v.handle)
}

func stateDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "rex-stack", "skills")
}

func (v *picker) setUsage(u map[string]Use) {
	v.usage = u
	v.most = 0
	for _, s := range v.all {
		v.most = max(v.most, u[s.Name].Count)
	}
}

// refilter finds the skills that match the search, in order, and keeps the
// cursor on the skill it was on.
func (v *picker) refilter() {
	var current string
	if v.sel < len(v.list) {
		current = v.all[v.list[v.sel].i].Name
	}
	words := strings.Fields(strings.ToLower(v.query))
	v.list = v.list[:0]
	for i, s := range v.all {
		if sc, marks, ok := score(s, words); ok {
			v.list = append(v.list, match{i: i, score: sc, marks: marks})
		}
	}
	slices.SortStableFunc(v.list, func(a, b match) int {
		sa, sb := v.all[a.i], v.all[b.i]
		ua, ub := v.usage[sa.Name], v.usage[sb.Name]
		if len(words) > 0 && a.score != b.score {
			return b.score - a.score
		}
		switch orders[v.order] {
		case "recent":
			if c := ub.Last.Compare(ua.Last); c != 0 {
				return c
			}
		case "a – z":
			return strings.Compare(sa.Name, sb.Name)
		case "largest":
			if sa.Bytes != sb.Bytes {
				return sb.Bytes - sa.Bytes
			}
		}
		if ua.Count != ub.Count {
			return ub.Count - ua.Count
		}
		if c := ub.Last.Compare(ua.Last); c != 0 {
			return c
		}
		return strings.Compare(sa.Name, sb.Name)
	})
	v.sel, v.top = 0, 0
	for k, m := range v.list {
		if v.all[m.i].Name == current && len(words) == 0 {
			v.sel = k
		}
	}
	v.scroll = 0
	v.changed = time.Now()
}

// score says how well a skill matches the words of a search: in its name
// best, in order, then letter by letter, then in its description. Every word
// must match. marks are the letters of the name that matched.
func score(s Skill, words []string) (int, []bool, bool) {
	name := []rune(strings.ToLower(s.Name))
	marks := make([]bool, len(name))
	desc := strings.ToLower(s.Description + " " + s.Source)
	total := 0
	for _, w := range words {
		word := []rune(w)
		if i := runeIndex(name, word); i >= 0 {
			switch {
			case len(word) == len(name):
				total += 2000
			case i == 0:
				total += 1000
			default:
				total += 600 - min(i, 100)
			}
			for k := i; k < i+len(word); k++ {
				marks[k] = true
			}
			continue
		}
		// A word of the name that starts as the search word does, as
		// "diagnosing" for "diagnose".
		if at, n := stem(name, word); n > 0 {
			total += 450
			for k := at; k < at+n; k++ {
				marks[k] = true
			}
			continue
		}
		// Letter by letter counts only while the letters stay close.
		if at, gaps, ok := fuzzy(name, word); ok && len(word) >= 2 && gaps <= 2*len(word) {
			total += 300 - min(gaps*15, 250)
			for _, k := range at {
				marks[k] = true
			}
			continue
		}
		if strings.Contains(desc, w) {
			total += 100
			continue
		}
		return 0, nil, false
	}
	return total, marks, true
}

func runeIndex(s, sub []rune) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if slices.Equal(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

// stem finds a word of name, between dashes or colons, that shares all but
// the last two letters of word with its start, and at least four. It returns
// where that word starts and how many letters match.
func stem(name, word []rune) (int, int) {
	for i := 0; i < len(name); i++ {
		if i > 0 && unicode.IsLetter(name[i-1]) {
			continue
		}
		n := 0
		for n < len(word) && i+n < len(name) && name[i+n] == word[n] {
			n++
		}
		if n >= 4 && n >= len(word)-2 {
			return i, n
		}
	}
	return 0, 0
}

// fuzzy finds the letters of word in s in order, and counts the letters
// between them.
func fuzzy(s, word []rune) (at []int, gaps int, ok bool) {
	k := 0
	for i, r := range s {
		if k < len(word) && r == word[k] {
			if len(at) > 0 {
				gaps += i - at[len(at)-1] - 1
			}
			at = append(at, i)
			k++
		}
	}
	return at, gaps, k == len(word)
}

func (v *picker) current() (Skill, bool) {
	if v.sel < len(v.list) {
		return v.all[v.list[v.sel].i], true
	}
	return Skill{}, false
}

func (v *picker) isPicked(name string) int {
	return slices.Index(v.picked, name)
}

func (v *picker) toggle() {
	s, ok := v.current()
	if !ok {
		return
	}
	if k := v.isPicked(s.Name); k >= 0 {
		v.picked = slices.Delete(v.picked, k, k+1)
	} else {
		v.picked = append(v.picked, s.Name)
		v.pickedAt[s.Name] = time.Now()
	}
}

func (v *picker) move(d int) {
	v.sel = max(0, min(len(v.list)-1, v.sel+d))
	v.scroll = 0
}

func (v *picker) say(s string) { v.toast, v.toastAt = s, time.Now() }

func (v *picker) handle(ev any) bool {
	if v.sending {
		select {
		case err := <-v.sent:
			if err != nil {
				v.sending = false
				v.say("Could not send: " + err.Error())
			} else {
				v.sentAt = time.Now()
			}
		default:
		}
		// The pane stays a moment, so the person sees what went where.
		return !v.sentAt.IsZero() && time.Since(v.sentAt) > 450*time.Millisecond
	}
	if v.counts != nil {
		select {
		case u := <-v.counts:
			v.setUsage(u)
			v.counts = nil
			if v.query == "" {
				v.refilter()
			}
		default:
		}
	}
	switch e := ev.(type) {
	case screen.Click:
		v.click(e)
	case screen.Key:
		return v.key(e)
	}
	return false
}

func (v *picker) key(k screen.Key) bool {
	switch k {
	case "ctrl+c":
		return true
	case "esc":
		switch {
		case v.query != "":
			v.query = ""
			v.refilter()
		case v.preview:
			v.preview = false
		default:
			return true
		}
	case "enter":
		v.send()
	case "tab":
		v.toggle()
		v.move(1)
	case "shift+tab":
		v.toggle()
		v.move(-1)
	case "down":
		v.move(1)
	case "up":
		v.move(-1)
	case "pgdown":
		if v.preview {
			v.scroll += 10
		} else {
			v.move(8)
		}
	case "pgup":
		if v.preview {
			v.scroll = max(0, v.scroll-10)
		} else {
			v.move(-8)
		}
	case "shift+down":
		v.scroll += 3
	case "shift+up":
		v.scroll = max(0, v.scroll-3)
	case "home":
		v.move(-len(v.list))
	case "end":
		v.move(len(v.list))
	case "right":
		v.preview = true
	case "left":
		v.preview = false
	case "ctrl+s":
		v.order = (v.order + 1) % len(orders)
		v.sortedAt = time.Now()
		v.refilter()
	case "ctrl+u":
		v.query = ""
		v.refilter()
	case "backspace":
		if v.query != "" {
			_, n := utf8.DecodeLastRuneInString(v.query)
			v.query = v.query[:len(v.query)-n]
			v.refilter()
		}
	default:
		if utf8.RuneCountInString(string(k)) == 1 && !strings.ContainsRune(string(k), 0x7f) {
			v.query += string(k)
			v.refilter()
		}
	}
	return false
}

// send puts the picked skills, or the one under the cursor, into the agent's
// prompt, and closes the pane when they are in.
func (v *picker) send() {
	names := v.picked
	if len(names) == 0 {
		s, ok := v.current()
		if !ok {
			return
		}
		names = []string{s.Name}
	}
	if v.target.Agent == "" {
		v.say("No agent runs in that pane. Start Claude Code, Codex or pi there first.")
		return
	}
	v.picked = names
	v.sending = true
	v.sent = make(chan error, 1)
	go func() { v.sent <- v.target.Insert(names) }()
}

func (v *picker) click(e screen.Click) {
	switch e.Button {
	case 64:
		if v.preview && e.Y >= v.previewY {
			v.scroll = max(0, v.scroll-3)
		} else {
			v.move(-1)
		}
	case 65:
		if v.preview && e.Y >= v.previewY {
			v.scroll += 3
		} else {
			v.move(1)
		}
	case 0:
		if v.rowH == 0 || e.Y < v.listY || (v.preview && e.Y >= v.previewY) {
			return
		}
		k := v.top + (e.Y-v.listY)/v.rowH
		if k < len(v.list) {
			if k == v.sel || e.X <= 3 {
				v.sel = k
				v.toggle()
			}
			v.sel, v.scroll = k, 0
		}
	}
}

// Drawing.

const pad = 2

func (v *picker) draw(c *screen.Canvas, now time.Time) {
	dt := now.Sub(v.last).Seconds()
	if v.last.IsZero() {
		dt = 0
	}
	v.last = now

	v.drawHeader(c, now)
	y := 4
	v.stats = c.H >= 34 && c.W >= 50
	if v.stats {
		v.drawStats(c, y, dt)
		y += 5
	}
	v.drawSearch(c, y, now)
	y += 4

	bottom := c.H - 4 // the tray, a line and the keys under the list
	if v.preview {
		split := y + max(6, (bottom-y)*2/5)
		v.previewY = split
		v.drawList(c, y, split-1, now)
		v.drawPreview(c, screen.Rect{X: pad - 1, Y: split, W: c.W - 2*pad + 2, H: bottom - split})
	} else {
		v.previewY = c.H
		v.drawList(c, y, bottom, now)
	}
	v.drawTray(c, c.H-4)
	v.drawKeys(c, now)
	if v.sending {
		v.drawSent(c)
	}
}

func (v *picker) agentColor() screen.RGB {
	switch v.agent {
	case Codex:
		return v.p.Blue
	case Pi:
		return v.p.Violet
	}
	return v.p.Orange
}

func (v *picker) drawHeader(c *screen.Canvas, now time.Time) {
	p := v.p
	t := float64(now.Sub(v.born).Milliseconds()) / 1000
	pulse := 0.5 + 0.5*math.Sin(t*3)
	x := pad
	c.Set(x, 1, '◆', screen.Fg(v.agentColor().Mix(p.Fg, 0.25*pulse)))
	x += 2
	x += c.Text(x, 1, "SKILLS", screen.Fg(p.Fg).Strong())
	x += c.Text(x, 1, "  ·  ", screen.Fg(p.Faint))
	x += c.Text(x, 1, v.agent.Title(), screen.Fg(v.agentColor()).Strong())
	note := ""
	switch {
	case v.target.Agent == "":
		note = "no agent in that pane"
	case v.target.Cwd != "":
		note = "in " + filepath.Base(v.target.Cwd)
	}
	if note != "" {
		st := screen.Fg(p.Dim)
		if v.target.Agent == "" {
			st = screen.Fg(p.Yellow)
		}
		c.Right(c.W-pad, 1, note, st)
	}
	ramp := []screen.RGB{v.agentColor(), p.Pink, p.Violet, p.Blue}
	for x := 0; x < c.W; x++ {
		f := float64(x) / float64(max(1, c.W-1))
		wave := 0.5 + 0.5*math.Sin(f*7-t*2)
		c.Set(x, 2, '━', screen.Fg(screen.Along(ramp, f).Mix(c.Bg, 0.6-0.35*wave)))
	}
}

// glide counts a large number up from zero when the pane opens. After that it
// shows the value as it is, because a search changes it with every key.
func (v *picker) glide(key string, to, dt float64) float64 {
	if v.last.Sub(v.born) > 1200*time.Millisecond {
		v.shown[key] = to
		return to
	}
	n := v.shown[key]
	n += (to - n) * min(1, dt*7)
	if math.Abs(to-n) < 0.5 {
		n = to
	}
	v.shown[key] = n
	return n
}

func (v *picker) drawStats(c *screen.Canvas, y int, dt float64) {
	p := v.p
	tokens := 0
	for _, name := range v.picked {
		for _, s := range v.all {
			if s.Name == name {
				tokens += s.Tokens()
			}
		}
	}
	shownList := v.glide("list", float64(len(v.list)), dt)
	label := "SKILLS"
	if v.query != "" {
		label = fmt.Sprintf("OF %d", len(v.all))
	}
	tok := v.glide("tokens", float64(tokens), dt)
	tokValue, tokLabel := fmt.Sprint(int(math.Round(tok))), "TOKENS TO LOAD"
	if tok >= 1000 {
		tokValue, tokLabel = fmt.Sprintf("%.1f", tok/1000), "K TOKENS TO LOAD"
	}
	// The cost reads green while it is small, and warms as it grows.
	heat := min(1, float64(tokens)/20000)
	cost := screen.Along([]screen.RGB{p.Green, p.Yellow, p.Orange, p.Red}, heat)
	stats := []struct {
		value, label string
		ramp         []screen.RGB
	}{
		{fmt.Sprint(int(math.Round(shownList))), label, []screen.RGB{v.agentColor(), p.Pink}},
		{fmt.Sprint(int(math.Round(v.glide("picked", float64(len(v.picked)), dt)))), "PICKED", []screen.RGB{p.Green, p.Cyan}},
		{tokValue, tokLabel, []screen.RGB{cost, cost.Mix(p.Fg, 0.25)}},
	}
	x := pad
	for _, s := range stats {
		w := max(screen.BigWidth(s.value), runewidth.StringWidth(s.label))
		if x+w > c.W-pad {
			break
		}
		c.Big(x, y, s.value, s.ramp)
		c.Text(x, y+3, s.label, screen.Fg(p.Dim))
		x += w + 5
	}
}

func (v *picker) drawSearch(c *screen.Canvas, y int, now time.Time) {
	p := v.p
	r := screen.Rect{X: pad - 1, Y: y, W: c.W - 2*pad + 2, H: 3}
	border := p.Line
	if v.query != "" {
		border = v.agentColor().Mix(c.Bg, 0.35)
	}
	c.Box(r, screen.Fg(border), "", screen.Style{}, "", screen.Style{})
	x := r.X + 2
	x += c.Text(x, y+1, "⌕ ", screen.Fg(v.agentColor()))
	// On the right: the order for a moment after ctrl+s changes it, and the
	// count of matches when the large numbers do not show it.
	note, st := "", screen.Fg(p.Faint)
	if v.query != "" && !v.stats {
		note = fmt.Sprintf("%d found", len(v.list))
	}
	if d := now.Sub(v.sortedAt); d < 1600*time.Millisecond {
		note = "↕ " + orders[v.order]
		st = screen.Fg(v.agentColor().Mix(c.Bg, max(0, float64(d-time.Second)/float64(600*time.Millisecond))))
	}
	room := r.W - 6 - runewidth.StringWidth(note) - 2
	if v.query == "" {
		c.Text(x+1, y+1, "Search skills by name or what they do", screen.Fg(p.Faint), room)
	} else {
		x += c.Text(x, y+1, tail(v.query, room-1), screen.Fg(p.Fg).Strong())
	}
	// The cursor blinks.
	if (now.Sub(v.born).Milliseconds()/530)%2 == 0 {
		c.Set(x, y+1, '▏', screen.Fg(v.agentColor()))
	}
	c.Right(r.X+r.W-2, y+1, note, st)
}

// tail is the end of s that fits in w columns.
func tail(s string, w int) string {
	for runewidth.StringWidth(s) > w && s != "" {
		_, n := utf8.DecodeRuneInString(s)
		s = s[n:]
	}
	return s
}

func (v *picker) drawList(c *screen.Canvas, y0, y1 int, now time.Time) {
	p := v.p
	rowH := 3
	if y1-y0 < 12 {
		rowH = 2
	}
	v.listY, v.rowH = y0, rowH
	if len(v.list) == 0 {
		v.drawNone(c, y0, y1)
		return
	}
	visible := max(1, (y1-y0)/rowH)
	if v.sel < v.top {
		v.top = v.sel
	}
	if v.sel >= v.top+visible {
		v.top = v.sel - visible + 1
	}
	w := c.W - 2*pad
	for k := v.top; k < min(len(v.list), v.top+visible); k++ {
		row := k - v.top
		y := y0 + row*rowH
		v.drawRow(c, v.list[k], k == v.sel, pad, y, w, now)
		// Rows come in one after another when the list changes.
		appear := screen.Since(v.changed.Add(time.Duration(min(row, 12))*22*time.Millisecond), now, 260*time.Millisecond)
		if now.Sub(v.born) < time.Second {
			appear = screen.Since(v.born.Add(time.Duration(row)*45*time.Millisecond), now, 420*time.Millisecond)
		}
		c.Fade(screen.Rect{X: 0, Y: y, W: c.W, H: rowH - 1}, 1-appear)
	}
	// A scroll bar at the right edge says where in the list the rows are.
	if len(v.list) > visible {
		h := y1 - y0
		th := max(1, h*visible/len(v.list))
		ty := y0 + (h-th)*v.top/max(1, len(v.list)-visible)
		for j := y0; j < y1; j++ {
			ch, col := '│', p.Line
			if j >= ty && j < ty+th {
				ch, col = '┃', p.Faint
			}
			c.Set(c.W-1, j, ch, screen.Fg(col))
		}
	}
}

func (v *picker) drawRow(c *screen.Canvas, m match, here bool, x, y, w int, now time.Time) {
	p := v.p
	s := v.all[m.i]
	u := v.usage[s.Name]
	order := v.isPicked(s.Name)
	// A picked row lies on green, which flares a moment when it is picked.
	// The cursor's row is raised, and has a bar in the agent's color.
	switch {
	case order >= 0:
		t := 0.8
		if here {
			t = 0.72
		}
		t -= 0.14 * (1 - screen.Since(v.pickedAt[s.Name], now, 400*time.Millisecond))
		c.Fill(x-2, y, w+2, 2, p.Green.Mix(c.Bg, t))
	case here:
		c.Fill(x-2, y, w+2, 2, p.Panel)
	}
	if here {
		c.Set(x-2, y, '▌', screen.Fg(v.agentColor()))
		c.Set(x-2, y+1, '▌', screen.Fg(v.agentColor()))
	}
	// The mark: a green pill with the number of the pick, as the skills go
	// into the prompt in that order.
	if order >= 0 {
		v.pill(c, x-1, y, fmt.Sprint(order+1), screen.Fg(c.Bg).On(p.Green).Strong(), p.Green)
	} else {
		c.Set(x, y, '○', screen.Fg(p.Faint))
	}
	nx := x + 3
	nameSt := screen.Fg(p.Fg).Strong()
	// The stats at the right, each in its column so they line up: how much it
	// was used, when last, and what it costs.
	right := x + w
	tok := s.Tokens()
	c.Right(right, y, compact(tok), screen.Fg(tokenColor(p, tok)))
	right -= 6
	switch {
	case u.Count > 0:
		lastSt := screen.Fg(p.Faint)
		if here || order >= 0 {
			lastSt = screen.Fg(p.Dim) // faint is lost on the row's fill
		}
		c.Right(right, y, short(u.Last), lastSt)
		c.Right(right-4, y, fmt.Sprintf("%d×", u.Count), screen.Fg(p.Dim))
		v.usageLine(c, right-18, y, 8, float64(u.Count)/float64(max(1, v.most)), here)
	case v.counts == nil && v.usage != nil:
		c.Right(right, y, "never used", screen.Fg(p.Faint))
	}
	right -= 19
	// The name, with the letters the search found lit. A plugin's skill has
	// the plugin's name in front, which steps back.
	room := right - nx - 1
	name := []rune(s.Name)
	prefix := 0
	if s.Source != "user" && s.Source != "project" && s.Source != "system" {
		prefix = len([]rune(s.Source)) + 1
	}
	used := 0
	for k, r := range name {
		rw := runewidth.RuneWidth(r)
		if used+rw > room {
			c.Set(nx+used-1, y, '…', nameSt)
			break
		}
		st := nameSt
		if k < prefix {
			st = screen.Fg(p.Violet.Mix(c.Bg, 0.2))
		}
		if k < len(m.marks) && m.marks[k] {
			st = screen.Fg(p.Yellow).Strong()
		}
		c.Set(nx+used, y, r, st)
		used += rw
	}
	// Where a skill comes from, when it is not the person's own or a plugin's.
	if (s.Source == "project" || s.Source == "system") && used+4 < room {
		col := p.Green
		if s.Source == "system" {
			col = p.Dim
		}
		c.Text(nx+used+2, y, s.Source, screen.Fg(col.Mix(c.Bg, 0.2)), room-used-2)
	}
	descSt := screen.Fg(p.Dim)
	if here {
		descSt = screen.Fg(p.Fg.Mix(p.Bg, 0.3))
	}
	c.Text(nx, y+1, s.Description, descSt, w-3)
}

// pill draws text on a color with round ends, made of half blocks, from x.
// It returns its width.
func (v *picker) pill(c *screen.Canvas, x, y int, text string, st screen.Style, col screen.RGB) int {
	c.Set(x, y, '▐', screen.Fg(col))
	n := c.Text(x+1, y, text, st)
	c.Set(x+1+n, y, '▌', screen.Fg(col))
	return n + 2
}

// usageLine draws a share of the most uses as a thin line in the header's
// colors, on a dotted track. Rows away from the cursor step back.
func (v *picker) usageLine(c *screen.Canvas, x, y, w int, share float64, here bool) {
	p := v.p
	ramp := []screen.RGB{v.agentColor(), p.Pink}
	halves := int(math.Round(max(0, min(1, share)) * float64(w*2)))
	for i := range w {
		col := screen.Along(ramp, float64(i)/float64(max(1, w-1)))
		if !here {
			col = col.Mix(c.Bg, 0.3)
		}
		switch n := halves - i*2; {
		case n >= 2:
			c.Set(x+i, y, '━', screen.Fg(col))
		case n == 1:
			c.Set(x+i, y, '╸', screen.Fg(col))
		default:
			c.Set(x+i, y, '·', screen.Fg(p.Line))
		}
	}
}

func tokenColor(p screen.Palette, tokens int) screen.RGB {
	switch {
	case tokens < 1000:
		return p.Green
	case tokens < 3000:
		return p.Cyan
	case tokens < 6000:
		return p.Yellow
	}
	return p.Orange
}

// compact writes a count of tokens in a few characters: 840, 2.1k, 12k.
func compact(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 10000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%dk", (n+500)/1000)
}

// short says how long ago t was in a few characters: 5m, 3h, 2d, 6w.
func short(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(1, int(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d < 120*24*time.Hour:
		return fmt.Sprintf("%dw", int(d.Hours()/24/7))
	}
	return fmt.Sprintf("%dmo", int(d.Hours()/24/30))
}

// long says how long ago t was, in words.
func long(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 48*time.Hour:
		return "yesterday"
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	}
	return t.Format("2 Jan 2006")
}

func (v *picker) drawNone(c *screen.Canvas, y0, y1 int) {
	p := v.p
	cy := y0 + max(1, (y1-y0)/2-2)
	if len(v.all) == 0 {
		c.Center(0, cy, c.W, "No skills yet", screen.Fg(p.Fg).Strong())
		c.Center(0, cy+1, c.W, v.agent.Title()+" has no skills installed here.", screen.Fg(p.Dim))
		return
	}
	c.Center(0, cy, c.W, "Nothing matches “"+v.query+"”", screen.Fg(p.Fg).Strong())
	c.Center(0, cy+1, c.W, "esc clears the search", screen.Fg(p.Dim))
}

func (v *picker) drawPreview(c *screen.Canvas, r screen.Rect) {
	p := v.p
	s, ok := v.current()
	if !ok || r.H < 4 {
		return
	}
	note := s.Source + " skill"
	if s.Source != "user" && s.Source != "project" && s.Source != "system" {
		note = "from " + s.Source
	}
	c.Box(r, screen.Fg(v.agentColor().Mix(c.Bg, 0.45)), s.Name, screen.Fg(p.Fg).Strong(), note, screen.Fg(p.Dim))
	in := screen.Rect{X: r.X + 2, Y: r.Y + 1, W: r.W - 4, H: r.H - 2}

	// What helps choose: how much it was used, and what it costs.
	u := v.usage[s.Name]
	var facts [][2]string
	switch {
	case v.counts != nil:
		facts = append(facts, [2]string{"…", "counting uses"})
	case u.Count == 0:
		facts = append(facts, [2]string{"never", "used"})
	case v.agent == Claude:
		facts = append(facts, [2]string{fmt.Sprintf("%d×", u.Count), "used · last " + long(u.Last)})
	default:
		facts = append(facts, [2]string{fmt.Sprint(u.Count), plural(u.Count, "session") + " · last " + long(u.Last)})
	}
	facts = append(facts,
		[2]string{"≈" + compact(s.Tokens()), "tokens"},
		[2]string{fmt.Sprint(s.Files), plural(s.Files, "file")})
	x := in.X
	for i, f := range facts {
		col := p.Fg
		if i == 1 {
			col = tokenColor(p, s.Tokens())
		}
		x += c.Text(x, in.Y, f[0], screen.Fg(col).Strong())
		x += c.Text(x, in.Y, " "+f[1], screen.Fg(p.Dim))
		x += c.Text(x, in.Y, "   ", screen.Fg(p.Dim))
	}
	// The description, then the SKILL.md under a rule.
	lines := wrap(inline(s.Description), in.W, "", "")
	for i := range lines {
		for k := range lines[i].spans {
			if lines[i].spans[k].kind == plain {
				lines[i].spans[k].kind = strong
			}
		}
	}
	lines = append(lines, mdLine{}, mdLine{spans: []span{{"SKILL.md", faint}}})
	body, ok := v.bodies[s.File]
	if !ok {
		body = Body(s)
		v.bodies[s.File] = body
	}
	lines = append(lines, render(body, in.W)...)
	room := in.H - 2
	v.scroll = max(0, min(v.scroll, len(lines)-room))
	for i := 0; i < room && v.scroll+i < len(lines); i++ {
		v.drawLine(c, in.X, in.Y+2+i, in.W, lines[v.scroll+i])
	}
	if len(lines) > room {
		pct := fmt.Sprintf(" %d%% ", 100*min(len(lines), v.scroll+room)/len(lines))
		c.Text(r.X+r.W-2-len(pct), r.Y+r.H-1, pct, screen.Fg(p.Faint))
	}
}

func (v *picker) drawLine(c *screen.Canvas, x, y, w int, l mdLine) {
	p := v.p
	if l.block {
		c.Fill(x, y, w, 1, p.Panel)
	}
	end := x + w
	for _, sp := range l.spans {
		var st screen.Style
		switch sp.kind {
		case strong:
			st = screen.Fg(p.Fg).Strong()
		case code:
			st = screen.Fg(p.Cyan)
		case faint:
			st = screen.Fg(p.Faint)
		case head1:
			st = screen.Fg(v.agentColor()).Strong()
		case head2:
			st = screen.Fg(p.Violet).Strong()
		case head3:
			st = screen.Fg(p.Blue).Strong()
		case mark:
			st = screen.Fg(v.agentColor())
		default:
			st = screen.Fg(p.Fg.Mix(p.Bg, 0.15))
		}
		if sp.text == "SKILL.md" && sp.kind == faint {
			n := c.Text(x, y, "SKILL.md ", screen.Fg(p.Dim))
			for i := x + n; i < end; i++ {
				c.Set(i, y, '─', screen.Fg(p.Line))
			}
			return
		}
		if x >= end {
			return
		}
		x += c.Text(x, y, sp.text, st, end-x)
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// drawTray shows the picked skills as they will go into the prompt.
func (v *picker) drawTray(c *screen.Canvas, y int) {
	p := v.p
	x := pad - 1
	chip := p.Green.Mix(c.Bg, 0.8)
	for i, name := range v.picked {
		mention := v.agent.Mention(name)
		if x+runewidth.StringWidth(mention)+2 > c.W-pad-4 {
			c.Text(x+1, y, fmt.Sprintf("+%d", len(v.picked)-i), screen.Fg(p.Dim))
			break
		}
		x += v.pill(c, x, y, mention, screen.Fg(p.Green).On(chip), chip) + 1
	}
}

func (v *picker) drawKeys(c *screen.Canvas, now time.Time) {
	p := v.p
	y := c.H - 2
	for x := 0; x < c.W; x++ {
		c.Set(x, y-1, '─', screen.Fg(p.Line))
	}
	if v.toast != "" && now.Sub(v.toastAt) < 4*time.Second {
		c.Text(pad, y, v.toast, screen.Fg(p.Yellow), c.W-2*pad)
		return
	}
	preview := [2]string{"→", "preview"}
	if v.preview {
		preview = [2]string{"←", "hide"}
	}
	send := [2]string{"⏎", "send"}
	if len(v.picked) > 0 {
		send[1] = fmt.Sprintf("send %d", len(v.picked))
	}
	x := pad
	for _, k := range [][2]string{send, {"tab", "pick"}, preview, {"esc", "close"}} {
		if x+12 > c.W {
			break
		}
		x += c.Text(x, y, k[0], screen.Fg(p.Fg).Strong())
		x += c.Text(x, y, " "+k[1]+"   ", screen.Fg(p.Dim))
	}
}

// drawSent covers the pane with what went to the agent, while it closes.
func (v *picker) drawSent(c *screen.Canvas) {
	p := v.p
	c.Fade(screen.Rect{X: 0, Y: 0, W: c.W, H: c.H}, 0.75)
	cy := c.H/2 - 2
	msg := fmt.Sprintf("Sending %d %s to %s", len(v.picked), plural(len(v.picked), "skill"), v.agent.Title())
	col := p.Fg
	if !v.sentAt.IsZero() {
		msg = fmt.Sprintf("✓ %d %s in %s's prompt", len(v.picked), plural(len(v.picked), "skill"), v.agent.Title())
		col = p.Green
	}
	c.Center(0, cy, c.W, msg, screen.Fg(col).Strong())
	c.Center(0, cy+2, c.W, strings.TrimSpace(v.agent.Prompt(v.picked)), screen.Fg(p.Green))
}
