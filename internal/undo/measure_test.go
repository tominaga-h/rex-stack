package undo

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// repo makes a git repository with a committed file, an uncommitted change,
// an untracked file and an ignored build folder.
func repo(t *testing.T) string {
	t.Helper()
	tempDirs = func() []string { return nil }
	t.Cleanup(func() { tempDirs = func() []string { return []string{os.TempDir()} } })
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", filepath.Dir(dir))
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write(".gitignore", "build/\n")
	write("docs/guide.md", "one")
	write("docs/api.md", "two")
	write("main.go", "package main")
	run("init", "-q")
	run("add", ".")
	run("commit", "-qm", "first")
	write("docs/guide.md", "one, changed")
	write("docs/draft.md", "new")
	write("build/out.js", "built")
	return dir
}

func TestMeasure(t *testing.T) {
	dir := repo(t)
	measureOf := func(command string) Report {
		return Measure(command, dir, Analyze(command, dir, os.Environ()))
	}

	r := measureOf("rm -rf docs")
	if r.Level != "ask" || r.Files != 3 || r.Uncommitted != 2 || len(r.Targets) != 1 || r.Targets[0].Tracked != 2 || !r.Undoable {
		t.Errorf("rm -rf docs: %+v", r)
	}
	for _, part := range r.Targets[0].Largest {
		if want := map[string]int{"guide.md": 1, "draft.md": 1, "api.md": 0}[part.Name]; part.Uncommitted != want {
			t.Errorf("%s: %d uncommitted, want %d", part.Name, part.Uncommitted, want)
		}
	}
	if r := measureOf("rm -rf build"); r.Level != "safe" {
		t.Errorf("rm -rf build: %s %v", r.Level, r.Reasons)
	}
	if r := measureOf("rm -f nothing-here.txt"); r.Level != "safe" || len(r.Targets) != 0 {
		t.Errorf("a missing file: %+v", r)
	}
	if r := measureOf("rm -rf $NOT_SET_ANYWHERE/"); r.Level != "danger" || len(r.Reasons) < 2 {
		t.Errorf("an unset variable: %s %v", r.Level, r.Reasons)
	}
	if r := measureOf("rm -rf " + filepath.Dir(dir)); r.Level != "danger" {
		t.Errorf("outside the project: %s %v", r.Level, r.Reasons)
	}
	r = measureOf("git reset --hard")
	if r.Level != "ask" || len(r.Targets) != 1 || !r.Targets[0].Git || filepath.Base(r.Targets[0].Path) != "guide.md" {
		t.Errorf("git reset --hard: %+v", r.Targets)
	}
	r = measureOf("git clean -fd")
	if len(r.Targets) != 1 || filepath.Base(r.Targets[0].Path) != "draft.md" || r.Uncommitted != 1 {
		t.Errorf("git clean -fd: %+v", r.Targets)
	}
	if r := measureOf("git push --force"); r.Level != "danger" || r.Undoable {
		t.Errorf("git push --force: %+v", r)
	}
}
