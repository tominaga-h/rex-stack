package skills

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// The kinds of text in a SKILL.md, each drawn in its own style.
const (
	plain = iota
	strong
	code
	faint
	head1
	head2
	head3
	mark // a bullet or a number in a list
)

type span struct {
	text string
	kind int
}

// mdLine is one row of a rendered SKILL.md. A block row is in a code block,
// drawn on a panel.
type mdLine struct {
	spans []span
	block bool
}

// render lays out markdown in rows width columns wide: headings, lists, quotes,
// code blocks, and code and bold text in a line. Code blocks and tables keep
// their lines, cut at the edge.
func render(md string, width int) []mdLine {
	var out []mdLine
	inCode := false
	blank := true
	for _, raw := range strings.Split(strings.ReplaceAll(md, "\t", "  "), "\n") {
		line := strings.TrimRight(raw, " ")
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		switch {
		case strings.HasPrefix(trimmed, "```"):
			inCode = !inCode
			continue
		case inCode:
			out = append(out, mdLine{spans: []span{{" " + line, code}}, block: true})
			blank = false
			continue
		case trimmed == "":
			if !blank {
				out = append(out, mdLine{})
			}
			blank = true
			continue
		}
		blank = false
		switch {
		case strings.HasPrefix(trimmed, "#"):
			level := len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
			kind := head3
			if level == 1 {
				kind = head1
			} else if level == 2 {
				kind = head2
			}
			text := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			out = append(out, wrap([]span{{text, kind}}, width, "", "")...)
		case strings.HasPrefix(trimmed, "|"):
			out = append(out, mdLine{spans: []span{{line, faint}}})
		case strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ "):
			pad := strings.Repeat(" ", indent)
			out = append(out, wrap(inline(trimmed[2:]), width, pad+"• ", pad+"  ")...)
		case numbered(trimmed) > 0:
			n := numbered(trimmed)
			pad := strings.Repeat(" ", indent)
			out = append(out, wrap(inline(trimmed[n:]), width, pad+trimmed[:n], pad+strings.Repeat(" ", n))...)
		case strings.HasPrefix(trimmed, ">"):
			out = append(out, wrap([]span{{strings.TrimSpace(trimmed[1:]), faint}}, width, "▎ ", "▎ ")...)
		default:
			pad := strings.Repeat(" ", indent)
			out = append(out, wrap(inline(trimmed), width, pad, pad)...)
		}
	}
	return out
}

// numbered is the length of a list number such as "12. " at the start of s,
// or 0.
func numbered(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(s) && s[i] == '.' && s[i+1] == ' ' {
		return i + 2
	}
	return 0
}

// inline splits a line at `code` and **bold** marks.
func inline(s string) []span {
	var out []span
	kind := plain
	var b strings.Builder
	push := func() {
		if b.Len() > 0 {
			out = append(out, span{b.String(), kind})
			b.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '`' && kind != strong:
			push()
			if kind == code {
				kind = plain
			} else {
				kind = code
			}
		case strings.HasPrefix(s[i:], "**") && kind != code:
			push()
			if kind == strong {
				kind = plain
			} else {
				kind = strong
			}
			i++
		default:
			b.WriteByte(s[i])
		}
	}
	push()
	return out
}

// wrap breaks spans into rows of width columns at spaces. The first row starts
// with first, and the rows after it with rest, so a list item's text lines up.
func wrap(spans []span, width int, first, rest string) []mdLine {
	type word struct {
		pieces []span
		space  bool // a space comes before it
	}
	var words []word
	space := false
	for _, s := range spans {
		for i, part := range strings.Split(s.text, " ") {
			if i > 0 {
				space = true
			}
			if part == "" {
				continue
			}
			if !space && len(words) > 0 {
				w := &words[len(words)-1]
				w.pieces = append(w.pieces, span{part, s.kind})
			} else {
				words = append(words, word{pieces: []span{{part, s.kind}}, space: space})
			}
			space = false
		}
	}
	var out []mdLine
	line := mdLine{spans: []span{{first, mark}}}
	used := runewidth.StringWidth(first)
	empty := true
	for _, w := range words {
		ww := 0
		for _, p := range w.pieces {
			ww += runewidth.StringWidth(p.text)
		}
		if !empty && used+1+ww > width {
			out = append(out, line)
			line = mdLine{spans: []span{{rest, mark}}}
			used, empty = runewidth.StringWidth(rest), true
		}
		if !empty && w.space {
			line.spans = append(line.spans, span{" ", plain})
			used++
		}
		line.spans = append(line.spans, w.pieces...)
		used += ww
		empty = false
	}
	return append(out, line)
}
