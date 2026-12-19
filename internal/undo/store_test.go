package undo

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestKeepAndRestore(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := repo(t)
	r := Measure("rm -rf docs", dir, Analyze("rm -rf docs", dir, os.Environ()))
	files := 0
	if err := Keep(r, func(n int) { files = n }); err != nil {
		t.Fatal(err)
	}
	if files != 3 {
		t.Errorf("progress said %d files", files)
	}
	e := Entry{Report: r, Decision: "copy", Decided: time.Now(), Kept: true}
	if err := Save(e); err != nil {
		t.Fatal(err)
	}

	// The command runs, and the folder is gone.
	if err := os.RemoveAll(filepath.Join(dir, "docs")); err != nil {
		t.Fatal(err)
	}
	list := List()
	if len(list) != 1 || list[0].ID != r.ID {
		t.Fatalf("list: %+v", list)
	}
	res, err := Restore(&list[0], nil)
	if err != nil || res.Restored != 3 {
		t.Fatalf("restore: %+v, %v", res, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "docs/guide.md")); string(data) != "one, changed" {
		t.Errorf("guide.md: %q", data)
	}
	if List()[0].Restored.IsZero() {
		t.Error("the entry does not say it was restored")
	}

	// A folder that is back in part gets only what is missing.
	os.Remove(filepath.Join(dir, "docs/api.md"))
	os.WriteFile(filepath.Join(dir, "docs/guide.md"), []byte("newer"), 0o644)
	res, err = Restore(&list[0], nil)
	if err != nil || res.Restored != 1 || res.Kept != 2 {
		t.Fatalf("second restore: %+v, %v", res, err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "docs/guide.md")); string(data) != "newer" {
		t.Errorf("a newer file was replaced: %q", data)
	}
}

func TestRestoreAfterGitRm(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := repo(t)
	before := string(git(dir, "status", "--porcelain"))
	r := Measure("git rm -rf docs", dir, Analyze("git rm -rf docs", dir, os.Environ()))
	if err := Keep(r, nil); err != nil {
		t.Fatal(err)
	}
	e := Entry{Report: r, Decision: "copy", Decided: time.Now(), Kept: true}
	Save(e)
	git(dir, "rm", "-rfq", "docs")
	os.RemoveAll(filepath.Join(dir, "docs"))
	if _, err := Restore(&e, nil); err != nil {
		t.Fatal(err)
	}
	if after := string(git(dir, "status", "--porcelain")); after != before {
		t.Errorf("git status after the restore:\n%s\nbefore:\n%s", after, before)
	}
}

func TestRestoreAfterGitReset(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := repo(t)
	r := Measure("git reset --hard", dir, Analyze("git reset --hard", dir, os.Environ()))
	if err := Keep(r, nil); err != nil {
		t.Fatal(err)
	}
	e := Entry{Report: r, Decision: "copy", Decided: time.Now(), Kept: true}
	Save(e)
	git(dir, "reset", "--hard")
	if data, _ := os.ReadFile(filepath.Join(dir, "docs/guide.md")); string(data) != "one" {
		t.Fatalf("the reset did not happen: %q", data)
	}
	if _, err := Restore(&e, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "docs/guide.md")); string(data) != "one, changed" {
		t.Errorf("guide.md: %q", data)
	}
}

func TestCloneAFolder(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a")
	os.MkdirAll(filepath.Join(src, "b"), 0o755)
	os.WriteFile(filepath.Join(src, "b", "c.txt"), []byte("c"), 0o644)
	dst := filepath.Join(t.TempDir(), "copy")
	if err := clone(src, dst); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "b", "c.txt")); string(data) != "c" {
		t.Errorf("c.txt: %q", data)
	}
	dst2 := filepath.Join(t.TempDir(), "copy2")
	if err := copyTree(src, dst2); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst2, "b", "c.txt")); string(data) != "c" {
		t.Errorf("copyTree c.txt: %q", data)
	}
}
