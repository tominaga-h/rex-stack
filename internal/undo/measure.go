package undo

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Target is one file or folder a command destroys, and what is in it.
type Target struct {
	Path  string `json:"path"`
	IsDir bool   `json:"dir,omitempty"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	// More says the count stopped early, so there are more files than Files.
	More bool `json:"more,omitempty"`
	// Uncommitted is how many files in it have changes Git does not have.
	Uncommitted int `json:"uncommitted,omitempty"`
	// Tracked is how many of its files Git tracks.
	Tracked int `json:"tracked,omitempty"`
	// Ignored says Git ignores it, or it is in a temporary folder.
	Ignored bool `json:"ignored,omitempty"`
	// Outside says it is outside the project the agent works in.
	Outside bool `json:"outside,omitempty"`
	// Danger says why this path alone is dangerous, such as "your home folder".
	Danger string `json:"danger,omitempty"`
	// Largest are the largest things in a folder.
	Largest []Part `json:"largest,omitempty"`
	// Git says the target is a file whose uncommitted changes a git command
	// throws away. Its copy restores the working version.
	Git bool `json:"git,omitempty"`
}

// Part is one thing in a folder.
type Part struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
	IsDir bool   `json:"dir,omitempty"`
	// Uncommitted is how many files in it have changes Git does not have.
	Uncommitted int `json:"uncommitted,omitempty"`
}

// Report is a command and everything it would destroy.
type Report struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Agent    string    `json:"agent"`
	Dir      string    `json:"dir"`
	Project  string    `json:"project"`
	Command  string    `json:"command"`
	Findings []Finding `json:"findings"`
	Targets  []Target  `json:"targets"`
	Files    int       `json:"files"`
	Bytes    int64     `json:"bytes"`
	More     bool      `json:"more,omitempty"`
	// Uncommitted is how many files have changes that only these files hold.
	Uncommitted int `json:"uncommitted"`
	// Undoable says a copy of the targets brings back all the command destroys.
	Undoable bool `json:"undoable"`
	// Level is "safe", "ask" or "danger".
	Level   string   `json:"level"`
	Reasons []string `json:"reasons,omitempty"`
}

// The walk of all targets stops after this many entries or this long.
const (
	walkEntries = 400_000
	walkTime    = 2 * time.Second
)

// Measure works out what the findings destroy.
func Measure(command, dir string, findings []Finding) Report {
	r := Report{ID: newID(), Time: time.Now(), Dir: dir, Command: command, Findings: findings, Undoable: true}
	r.Project = gitRoot(dir)
	if r.Project == "" {
		r.Project = dir
	}
	deadline := time.Now().Add(walkTime)
	entries := 0
	for _, f := range findings {
		if !f.Undoable {
			r.Undoable = false
			r.Reasons = append(r.Reasons, "It "+f.Verb+", and no copy brings that back.")
		}
		for _, u := range f.Unknown {
			r.Reasons = append(r.Reasons, "rexstack cannot tell what it deletes: "+u+".")
		}
		if f.Git != nil {
			r.Targets = append(r.Targets, gitTargets(f)...)
			continue
		}
		for _, p := range f.Paths {
			if slices.ContainsFunc(r.Targets, func(t Target) bool { return t.Path == p }) {
				continue
			}
			if t, ok := measure(p, r.Project, deadline, &entries); ok {
				r.Targets = append(r.Targets, t)
			}
		}
	}
	safe := len(r.Reasons) == 0
	for _, t := range r.Targets {
		r.Files += t.Files
		r.Bytes += t.Bytes
		r.More = r.More || t.More
		r.Uncommitted += t.Uncommitted
		if t.Danger != "" {
			r.Reasons = append(r.Reasons, "It deletes "+t.Danger+".")
		} else if t.Outside {
			r.Reasons = append(r.Reasons, "It deletes "+tilde(t.Path)+", outside this project.")
		}
		safe = safe && t.Ignored
	}
	switch {
	case safe:
		r.Level = "safe"
	case len(r.Reasons) > 0:
		r.Level = "danger"
	default:
		r.Level = "ask"
	}
	return r
}

func newID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// measure counts what is in path. A path that does not exist destroys nothing.
func measure(path, project string, deadline time.Time, entries *int) (Target, bool) {
	info, err := os.Lstat(path)
	if err != nil {
		return Target{}, false
	}
	t := Target{Path: path, IsDir: info.IsDir()}
	t.Danger = danger(path)
	temp := isTemp(path)
	t.Outside = !temp && path != project && !strings.HasPrefix(path, project+"/")
	switch {
	case !info.IsDir():
		t.Files, t.Bytes = 1, info.Size()
	case t.Danger != "" && !strings.Contains(t.Danger, ", "):
		// The whole disk or the home folder: counting it says nothing new.
		t.More = true
	default:
		parts := map[string]*Part{}
		filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			*entries++
			if *entries > walkEntries || time.Now().After(deadline) {
				t.More = true
				return filepath.SkipAll
			}
			if err != nil || p == path {
				return nil
			}
			rel, _ := filepath.Rel(path, p)
			top, _, _ := strings.Cut(rel, string(filepath.Separator))
			part := parts[top]
			if part == nil {
				part = &Part{Name: top}
				parts[top] = part
			}
			if p == filepath.Join(path, top) && d.IsDir() {
				part.IsDir = true
			}
			if d.IsDir() {
				return nil
			}
			t.Files++
			part.Files++
			if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
				t.Bytes += fi.Size()
				part.Bytes += fi.Size()
			}
			return nil
		})
		for _, p := range parts {
			t.Largest = append(t.Largest, *p)
		}
		slices.SortFunc(t.Largest, func(a, b Part) int { return int(b.Bytes - a.Bytes) })
		t.Largest = t.Largest[:min(len(t.Largest), 6)]
	}
	if temp {
		t.Ignored = true
		return t, true
	}
	if root := gitRoot(filepath.Dir(path)); root != "" {
		rel, _ := filepath.Rel(root, path)
		if rel == "." {
			rel = ":/"
		}
		if exec.Command("git", "-C", root, "check-ignore", "-q", "--", rel).Run() == nil {
			t.Ignored = true
		} else {
			status := git(root, "status", "--porcelain", "-z", "--untracked-files=all", "--", rel)
			t.Uncommitted = count(status)
			// Which part of the folder each change is in.
			for _, entry := range strings.Split(string(status), "\x00") {
				if len(entry) < 4 {
					continue
				}
				inside, err := filepath.Rel(path, filepath.Join(root, entry[3:]))
				if err != nil || strings.HasPrefix(inside, "..") {
					continue
				}
				top, _, _ := strings.Cut(inside, string(filepath.Separator))
				for i := range t.Largest {
					if t.Largest[i].Name == top {
						t.Largest[i].Uncommitted++
					}
				}
			}
			if !t.More {
				t.Tracked = count(git(root, "ls-files", "-z", "--", rel))
			}
		}
	}
	return t, true
}

// gitTargets finds the files a git command throws away work in.
func gitTargets(f Finding) []Target {
	dir := f.Paths[0]
	root := gitRoot(dir)
	if root == "" {
		return nil
	}
	var names []string
	switch f.Git[0] {
	case "clean":
		args := []string{"clean"}
		for _, a := range f.Git[1:] {
			switch {
			case a == "--force":
				a = "--dry-run"
			case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--"):
				a = strings.ReplaceAll(a, "f", "n")
			}
			args = append(args, a)
		}
		for _, line := range strings.Split(string(git(dir, args...)), "\n") {
			if name, ok := strings.CutPrefix(line, "Would remove "); ok {
				rel, _ := filepath.Rel(root, filepath.Join(dir, name))
				names = append(names, rel)
			}
		}
		var out []Target
		deadline, entries := time.Now().Add(walkTime), 0
		for _, n := range names {
			if t, ok := measure(filepath.Join(root, n), root, deadline, &entries); ok {
				t.Ignored, t.Uncommitted = false, max(t.Uncommitted, t.Files)
				out = append(out, t)
			}
		}
		return out
	default:
		// reset --hard, checkout and restore: the files whose changes go.
		args := []string{"diff", "--name-only", "-z", "HEAD"}
		if i := slices.Index(f.Git, "--"); i >= 0 {
			args = append(args, f.Git[i:]...)
		}
		for _, n := range strings.Split(string(git(root, args...)), "\x00") {
			if n != "" {
				names = append(names, n)
			}
		}
	}
	var out []Target
	for _, n := range names {
		p := filepath.Join(root, n)
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		out = append(out, Target{Path: p, Files: 1, Bytes: info.Size(), Uncommitted: 1, Git: true})
	}
	return out
}

func gitRoot(dir string) string {
	return strings.TrimSpace(string(git(dir, "rev-parse", "--show-toplevel")))
}

func git(dir string, args ...string) []byte {
	out, _ := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return out
}

func count(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	return bytes.Count(b, []byte{0})
}

// tempDirs are the folders for temporary files. Tests change it, because they
// work in one.
var tempDirs = func() []string {
	return []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}
}

func isTemp(path string) bool {
	for _, t := range tempDirs() {
		t = strings.TrimSuffix(t, "/")
		if path == t || strings.HasPrefix(path, t+"/") {
			return path != t
		}
	}
	return false
}

// danger says what a path is, if deleting it is a disaster in itself.
func danger(path string) string {
	home, _ := os.UserHomeDir()
	switch {
	case path == "/":
		return "the whole disk"
	case path == home:
		return "your home folder"
	case strings.HasPrefix(home, path+"/"):
		return tilde(path) + ", which holds your home folder"
	case filepath.Dir(path) == home:
		return tilde(path) + ", a folder at the top of your home"
	case !strings.HasPrefix(path, home+"/") && !isTemp(path):
		return tilde(path) + ", outside your home"
	}
	return ""
}

func tilde(path string) string {
	home, _ := os.UserHomeDir()
	if home != "" && strings.HasPrefix(path, home+"/") {
		return "~/" + path[len(home)+1:]
	}
	return path
}
