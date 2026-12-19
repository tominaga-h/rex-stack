package undo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalyze(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"docs/a.md", "build/out.js", "notes.txt"} {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		os.WriteFile(path, []byte("x"), 0o644)
	}
	env := []string{"HOME=/Users/me", "OUT=build"}
	type want struct {
		verb     string
		paths    []string
		undoable bool
		unknown  string
	}
	for _, tt := range []struct {
		command string
		want    []want
	}{
		{"ls -la && git status", nil},
		{"echo rm -rf /", nil},
		{"rm -rf docs", []want{{"deletes", []string{dir + "/docs"}, true, ""}}},
		{"rm -rf $OUT notes.txt", []want{{"deletes", []string{dir + "/build", dir + "/notes.txt"}, true, ""}}},
		{"rm -rf $BUILD_DIR/", []want{{"deletes", []string{"/"}, true, "$BUILD_DIR is not set"}}},
		{"rm -rf ${BUILD_DIR:-build}", []want{{"deletes", []string{dir + "/build"}, true, ""}}},
		{"rm -rf ~/projects", []want{{"deletes", []string{"/Users/me/projects"}, true, ""}}},
		{"cd docs && rm *.md", []want{{"deletes", []string{dir + "/docs/a.md"}, true, ""}}},
		{`rm -rf "$(pwd)/build"`, []want{{"deletes", []string{dir + "/build"}, true, ""}}},
		{`rm -rf "$(git rev-parse --show-toplevel)/build"`, []want{{"deletes", []string{}, true, "the output of a command"}}},
		{"sudo rm -r -- -weird", []want{{"deletes", []string{dir + "/-weird"}, true, ""}}},
		{"find . -name '*.log' -delete", []want{{"deletes files it finds in", []string{dir}, true, ""}}},
		{"find build -type f -exec rm {} +", []want{{"deletes files it finds in", []string{dir + "/build"}, true, ""}}},
		{"find . -name '*.go'", nil},
		{"mv a.txt notes.txt", []want{{"overwrites", []string{dir + "/notes.txt"}, true, ""}}},
		{"mv a.txt new.txt", nil},
		{"git clean -fdx", []want{{"deletes the files Git does not track in", []string{dir}, true, ""}}},
		{"git clean -n", nil},
		{"git rm -rf docs", []want{{"deletes", []string{dir + "/docs"}, true, ""}}},
		{"git rm -r --cached docs", nil},
		{"git reset --hard HEAD~1", []want{{"throws away the uncommitted changes in", []string{dir}, true, ""}}},
		{"git reset --soft HEAD~1", nil},
		{"git checkout -- .", []want{{"throws away the uncommitted changes in", []string{dir}, true, ""}}},
		{"git checkout main", nil},
		{"git restore --staged a.go", nil},
		{"git push --force origin main", []want{{"rewrites the history of the remote branch", nil, false, ""}}},
		{"git push origin main", nil},
		{"terraform destroy -auto-approve", []want{{"destroys the infrastructure Terraform manages", nil, false, ""}}},
		{`psql -c "DROP TABLE users"`, []want{{"deletes data from a database", nil, false, ""}}},
		{`bash -c "rm -rf docs"`, []want{{"deletes", []string{dir + "/docs"}, true, ""}}},
		{"ls | xargs rm", []want{{"deletes", nil, true, "xargs"}}},
		{"rm -rf (", nil},
	} {
		got := Analyze(tt.command, dir, env)
		if len(got) != len(tt.want) {
			t.Errorf("%s: %d findings, want %d: %+v", tt.command, len(got), len(tt.want), got)
			continue
		}
		for i, w := range tt.want {
			g := got[i]
			if g.Verb != w.verb || g.Undoable != w.undoable || (w.paths != nil && strings.Join(g.Paths, ",") != strings.Join(w.paths, ",")) {
				t.Errorf("%s: %+v, want %+v", tt.command, g, w)
			}
			if w.unknown != "" && !strings.Contains(strings.Join(g.Unknown, "; "), w.unknown) {
				t.Errorf("%s: unknown %q, want %q", tt.command, g.Unknown, w.unknown)
			}
			if w.unknown == "" && len(g.Unknown) > 0 {
				t.Errorf("%s: unexpected unknown %q", tt.command, g.Unknown)
			}
		}
	}
}
