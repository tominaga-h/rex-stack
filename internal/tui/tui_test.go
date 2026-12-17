package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupWritesTheSkillWithThePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	// The server is there, so Setup does not run claude mcp add.
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{"rex-tui":{"command":"x"}}}`), 0o644)
	lines, err := Setup("/plugins/rex stack/bin/rexstack")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(home, ".claude", "skills", "rex-tui", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "`'/plugins/rex stack/bin/rexstack' tui open FILE`") || strings.Contains(s, "REXSTACK") {
		t.Errorf("the skill names rexstack by its path:\n%s", s)
	}
	if !strings.HasPrefix(s, "---\nname: rex-tui\n") {
		t.Error("the skill keeps its front matter")
	}
	if len(lines) != 3 || !strings.Contains(lines[0], "has the rex-tui") {
		t.Errorf("lines: %q", lines)
	}
	page, err := os.ReadFile(filepath.Join(home, ".claude", "skills", "rex-tui", "examples", "choose", "a.html"))
	if err != nil {
		t.Fatal(err)
	}
	sheet := filepath.Join(home, ".local", "state", "rex-stack", "tui", "rex.css")
	if !strings.Contains(string(page), `href="`+sheet+`"`) {
		t.Errorf("the example's page does not link %s", sheet)
	}
	if _, err := os.Stat(sheet); err != nil {
		t.Errorf("no style sheet: %v", err)
	}
}
