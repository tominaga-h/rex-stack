package skills

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattn/go-runewidth"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func skill(name, desc string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n\n# " + name + "\n\nBody.\n"
}

func TestFrontmatter(t *testing.T) {
	cases := []struct {
		text, key, want string
	}{
		{"---\nname: a\ndescription: Plain words.\n---\n", "description", "Plain words."},
		{"---\ndescription: \"Quoted: with a \\\"quote\\\".\"\n---\n", "description", `Quoted: with a "quote".`},
		{"---\ndescription: 'It''s single.'\n---\n", "description", "It's single."},
		{"---\ndescription: >\n  Folded over\n  two lines.\nname: x\n---\n", "description", "Folded over two lines."},
		{"---\ndescription: |-\n  Kept\n  lines.\n---\n", "description", "Kept lines."},
		{"---\ndescription: Goes on\n  to the next line.\n---\n", "description", "Goes on to the next line."},
		{"---\r\nname: crlf\r\ndescription: Windows.\r\n---\r\n", "name", "crlf"},
		{"---\nname: a\n---\ndescription: after the end\n", "description", ""},
		{"no frontmatter", "name", ""},
	}
	for _, c := range cases {
		if got := frontmatter(c.text)[c.key]; got != c.want {
			t.Errorf("frontmatter(%q)[%s] = %q, want %q", c.text, c.key, got, c.want)
		}
	}
}

func names(list []Skill) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.Name+"@"+s.Source)
	}
	return out
}

func TestFindClaude(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(t.TempDir(), "app")
	cwd := filepath.Join(repo, "web")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	os.MkdirAll(cwd, 0o755)

	write(t, filepath.Join(home, ".claude/skills/tdd/SKILL.md"), skill("tdd", "Tests first."))
	write(t, filepath.Join(home, ".claude/skills/review/SKILL.md"), skill("review", "The person's review."))
	write(t, filepath.Join(home, ".claude/skills/hidden/SKILL.md"), "---\nname: hidden\ndescription: x\nuser-invocable: false\n---\n")
	write(t, filepath.Join(home, ".claude/skills/nodesc/SKILL.md"), "---\nname: nodesc\n---\n")
	write(t, filepath.Join(repo, ".claude/skills/review/SKILL.md"), skill("review", "The project's review wins."))

	// Plugins: one with its skills folder, one whose plugin.json names a
	// skill, one turned off, and one for another project.
	plugins := filepath.Join(home, ".claude/plugins")
	write(t, filepath.Join(plugins, "a/skills/draw/SKILL.md"), skill("draw", "Draws."))
	write(t, filepath.Join(plugins, "b/.claude-plugin/plugin.json"), `{"name":"bee","skills":["./skills/eng/plan"]}`)
	write(t, filepath.Join(plugins, "b/skills/eng/plan/SKILL.md"), skill("plan", "Plans."))
	write(t, filepath.Join(plugins, "c/skills/off/SKILL.md"), skill("off", "Off."))
	write(t, filepath.Join(plugins, "d/skills/far/SKILL.md"), skill("far", "Elsewhere."))
	write(t, filepath.Join(plugins, "installed_plugins.json"), `{"version":2,"plugins":{
		"artist@m": [{"scope":"user","installPath":"`+filepath.Join(plugins, "a")+`"}],
		"bee@m": [{"scope":"user","installPath":"`+filepath.Join(plugins, "b")+`"}],
		"off@m": [{"scope":"user","installPath":"`+filepath.Join(plugins, "c")+`"}],
		"far@m": [{"scope":"local","projectPath":"/elsewhere","installPath":"`+filepath.Join(plugins, "d")+`"}]}}`)
	write(t, filepath.Join(home, ".claude/settings.json"), `{"enabledPlugins":{"artist@m":true,"bee@m":true,"off@m":false,"far@m":true}}`)

	got := names(Find(Claude, cwd, home))
	slices.Sort(got)
	want := []string{"artist:draw@artist", "bee:plan@bee", "review@project", "tdd@user"}
	if !slices.Equal(got, want) {
		t.Errorf("Find = %v, want %v", got, want)
	}
}

func TestFindCodexAndPi(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	write(t, filepath.Join(home, ".codex/skills/one/SKILL.md"), skill("one", "One."))
	write(t, filepath.Join(home, ".codex/skills/.system/creator/SKILL.md"), skill("creator", "Bundled."))
	write(t, filepath.Join(cwd, ".agents/skills/local/SKILL.md"), skill("local", "Here."))
	got := names(Find(Codex, cwd, home))
	slices.Sort(got)
	if want := []string{"creator@system", "local@project", "one@user"}; !slices.Equal(got, want) {
		t.Errorf("codex: %v, want %v", got, want)
	}

	// pi finds skills in folders below folders.
	write(t, filepath.Join(home, ".pi/agent/skills/group/deep/SKILL.md"), skill("deep", "Deep."))
	write(t, filepath.Join(home, ".pi/agent/skills/top/SKILL.md"), skill("top", "Top."))
	got = names(Find(Pi, cwd, home))
	slices.Sort(got)
	if want := []string{"deep@user", "local@project", "top@user"}; !slices.Equal(got, want) {
		t.Errorf("pi: %v, want %v", got, want)
	}
}

func TestSkillFacts(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "s/SKILL.md"), skill("s", "S.")+strings.Repeat("x", 400))
	write(t, filepath.Join(dir, "s/references/a.md"), "a")
	write(t, filepath.Join(dir, "s/node_modules/big/index.js"), "x")
	s, ok := read(filepath.Join(dir, "s"), "user")
	if !ok {
		t.Fatal("not read")
	}
	if s.Files != 2 {
		t.Errorf("Files = %d, want 2", s.Files)
	}
	if s.Tokens() < 100 || s.Tokens() > 130 {
		t.Errorf("Tokens = %d", s.Tokens())
	}
	if b := Body(s); !strings.HasPrefix(b, "# s") {
		t.Errorf("Body starts %q", b[:10])
	}
}

func TestPrompt(t *testing.T) {
	names := []string{"emil-color", "figma:use"}
	for agent, want := range map[Agent]string{
		Claude: "/emil-color /figma:use ",
		Codex:  "$emil-color $figma:use ",
		Pi:     "/skill:emil-color /skill:figma:use ",
	} {
		if got := agent.Prompt(names); got != want {
			t.Errorf("%s: %q, want %q", agent, got, want)
		}
	}
	if agentOf("claude", "2.1.333") != Claude || agentOf("pi", "node") != Pi || agentOf("", "codex") != Codex || agentOf("zsh") != "" {
		t.Error("agentOf")
	}
}

func TestPromptRows(t *testing.T) {
	claude := "header\n────────\n❯ first\n  second\n  thi"
	if n := promptRows(claude); n != 2 {
		t.Errorf("rows = %d, want 2", n)
	}
	if n := promptRows("────\n❯ only"); n != 0 {
		t.Errorf("rows = %d, want 0", n)
	}
	if n := promptRows("no box\n$ "); n != -1 {
		t.Errorf("rows = %d, want -1", n)
	}
}

func TestSessionUsage(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(t.TempDir(), "usage.json")
	listed := `{"type":"message","content":"### Available skills\n- one: x (file: /h/.codex/skills/one/SKILL.md)"}`
	mentioned := `{"type":"message","content":"<skill>\n<name>one</name>\n<path>/h/.codex/skills/one/SKILL.md</path>"}`
	read := `{"type":"response_item","payload":{"type":"function_call","arguments":"{\"cmd\":\"cat /h/.codex/skills/two/SKILL.md\"}"}}`
	// A compacted history holds calls and the list of every skill.
	compacted := `{"type":"compacted","payload":{"replacement_history":[{"type":"function_call"},{"text":"- three: x (file: /h/.codex/skills/three/SKILL.md)"}]}}`
	write(t, filepath.Join(root, "2026/12/a.jsonl"), listed+"\n"+mentioned+"\n"+mentioned+"\n")
	write(t, filepath.Join(root, "2026/12/b.jsonl"), read+"\n"+mentioned+"\n")
	write(t, filepath.Join(root, "2026/12/c.jsonl"), listed+"\n"+compacted+"\n")

	u := sessionUsage(root, cache, codexLine)
	if u["one"].Count != 2 || u["two"].Count != 1 || len(u) != 2 {
		t.Errorf("usage = %v", u)
	}
	// What a file used is kept, and read again only when the file changes.
	write(t, filepath.Join(root, "2026/12/c.jsonl"), listed+"\n"+read+"\n")
	later := time.Now().Add(time.Second)
	os.Chtimes(filepath.Join(root, "2026/12/c.jsonl"), later, later)
	if u := sessionUsage(root, cache, codexLine); u["two"].Count != 2 {
		t.Errorf("after a change: %v", u)
	}

	pi := `{"type":"message","content":[{"type":"text","text":"<skill name=\"diagnose\" location=\"/p/SKILL.md\">"}]}` + "\n" +
		`{"type":"toolCall","name":"read","arguments":{"path":"/h/.pi/agent/skills/agent-rules/SKILL.md"}}`
	write(t, filepath.Join(root, "pi/s.jsonl"), pi+"\n")
	found := scanFile(filepath.Join(root, "pi/s.jsonl"), piLine)
	if !slices.Equal(found, []string{"diagnose", "agent-rules"}) {
		t.Errorf("pi found %v", found)
	}
}

func TestClaudeUsage(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".claude.json")
	write(t, file, `{"other":1,"skillUsage":{"tdd":{"usageCount":4,"lastUsedAt":1785362403634}}}`)
	u := claudeUsage(file)
	if u["tdd"].Count != 4 || u["tdd"].Last.UnixMilli() != 1785362403634 {
		t.Errorf("usage = %v", u)
	}
}

func TestScore(t *testing.T) {
	list := []Skill{
		{Name: "emil-color", Description: "OKLCH palettes"},
		{Name: "color-grading", Description: "Video"},
		{Name: "typography", Description: "Fonts and color of text"},
		{Name: "cargo", Description: "Rust builds"},
		{Name: "mattpocock-skills:code-review", Description: "Reviews"},
		{Name: "diagnosing-bugs", Description: "Find the cause"},
		{Name: "swift-concurrency", Description: "Diagnose data races"},
	}
	rank := func(q string) []string {
		var got []string
		type r struct {
			n string
			s int
		}
		var rs []r
		for _, s := range list {
			if sc, _, ok := score(s, strings.Fields(q)); ok {
				rs = append(rs, r{s.Name, sc})
			}
		}
		slices.SortStableFunc(rs, func(a, b r) int { return b.s - a.s })
		for _, x := range rs {
			got = append(got, x.n)
		}
		return got
	}
	if got := rank("color"); !slices.Equal(got, []string{"color-grading", "emil-color", "typography"}) {
		t.Errorf("color: %v", got)
	}
	if got := rank("ecol"); !slices.Equal(got, []string{"emil-color"}) {
		t.Errorf("ecol: %v", got)
	}
	if got := rank("color oklch"); !slices.Equal(got, []string{"emil-color"}) {
		t.Errorf("two words: %v", got)
	}
	if got := rank("diagnose"); !slices.Equal(got, []string{"diagnosing-bugs", "swift-concurrency"}) {
		t.Errorf("stem: %v", got)
	}
}

func TestRenderFits(t *testing.T) {
	md := "# Title\n\nSome **bold** and `code` words that go on for a while and must wrap at the edge.\n\n- a bullet that is also long enough to wrap onto a second row\n1. first\n\n```\nlong code line that is not wrapped at all because code keeps its lines\n```\n"
	lines := render(md, 30)
	for _, l := range lines {
		w := 0
		for _, s := range l.spans {
			w += runewidth.StringWidth(s.text)
		}
		if w > 30 && !l.block {
			t.Errorf("row too wide (%d): %v", w, l.spans)
		}
	}
	var kinds []int
	for _, l := range lines {
		for _, s := range l.spans {
			kinds = append(kinds, s.kind)
		}
	}
	for _, k := range []int{head1, strong, code, mark} {
		if !slices.Contains(kinds, k) {
			t.Errorf("no span of kind %d", k)
		}
	}
}
