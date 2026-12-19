package undo

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Entry is one command the person decided on, and the copy kept of what it
// destroyed.
type Entry struct {
	Report
	// Decision is "copy", "allow" or "deny".
	Decision string    `json:"decision"`
	Decided  time.Time `json:"decided"`
	// Kept says a copy of the targets is in the entry's files folder.
	Kept bool `json:"kept,omitempty"`
	// Restored is when the copy was put back, or zero.
	Restored time.Time `json:"restored,omitzero"`
}

// keepFor is how long a copy is kept.
const keepFor = 7 * 24 * time.Hour

// Root is the folder that holds the copies and the questions that wait for an
// answer.
func Root() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "rex-stack", "undo")
}

func entryDir(id string) string { return filepath.Join(Root(), id) }

// copyOf is where the copy of path is kept in an entry.
func copyOf(id, path string) string { return filepath.Join(entryDir(id), "files", path) }

// Save writes an entry.
func Save(e Entry) error {
	if err := os.MkdirAll(entryDir(e.ID), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(entryDir(e.ID), "entry.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(entryDir(e.ID), "entry.json"))
}

// List returns the entries, newest first. It deletes the ones older than a
// week first.
func List() []Entry {
	dirs, _ := os.ReadDir(Root())
	var out []Entry
	for _, d := range dirs {
		if !d.IsDir() || d.Name() == "pending" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(Root(), d.Name(), "entry.json"))
		if err != nil {
			continue
		}
		var e Entry
		if json.Unmarshal(data, &e) != nil {
			continue
		}
		if time.Since(e.Decided) > keepFor {
			os.RemoveAll(filepath.Join(Root(), d.Name()))
			continue
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int { return b.Decided.Compare(a.Decided) })
	return out
}

// Delete removes an entry and its copy.
func Delete(id string) error {
	if id == "" || strings.ContainsAny(id, "/.") {
		return errors.New("not an entry")
	}
	return os.RemoveAll(entryDir(id))
}

// Keep copies every target into the entry's files folder. It calls progress
// with the files copied so far. An APFS clone takes no space until the files
// change, and a folder clones in one call; elsewhere it copies.
func Keep(r Report, progress func(files int)) error {
	done := 0
	for _, t := range r.Targets {
		dst := copyOf(r.ID, t.Path)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := clone(t.Path, dst); err != nil {
			return err
		}
		done += t.Files
		if progress != nil {
			progress(done)
		}
	}
	return nil
}

// clone copies src to dst, which must not exist.
func clone(src, dst string) error {
	err := unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW)
	if err == nil {
		return nil
	}
	if !errors.Is(err, unix.EXDEV) && !errors.Is(err, unix.ENOTSUP) && !errors.Is(err, unix.ENOSYS) {
		return &fs.PathError{Op: "clone", Path: src, Err: err}
	}
	return copyTree(src, dst)
}

// copyTree copies a file, a link or a folder with what is in it.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(to, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, to)
		case info.Mode().IsRegular():
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			return out.Close()
		}
		return nil
	})
}

// Result is what a restore did.
type Result struct {
	// Restored counts the files put back, and Kept the ones left as they were,
	// because a file of the same name is there now.
	Restored, Kept int
}

// Restore puts the copy of every target back. A file that exists again stays
// as it is, unless the target is a git file, whose copy is the work that was
// thrown away: then the current file moves into the entry first.
func Restore(e *Entry, progress func(files int)) (Result, error) {
	var res Result
	for _, t := range e.Targets {
		src := copyOf(e.ID, t.Path)
		if _, err := os.Lstat(src); err != nil {
			continue
		}
		_, err := os.Lstat(t.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := os.MkdirAll(filepath.Dir(t.Path), 0o755); err != nil {
				return res, err
			}
			if err := clone(src, t.Path); err != nil {
				return res, err
			}
			res.Restored += t.Files
		case err != nil:
			return res, err
		case t.Git:
			aside := filepath.Join(entryDir(e.ID), "replaced", t.Path)
			if err := os.MkdirAll(filepath.Dir(aside), 0o700); err != nil {
				return res, err
			}
			os.RemoveAll(aside)
			if err := os.Rename(t.Path, aside); err != nil {
				return res, err
			}
			if err := clone(src, t.Path); err != nil {
				return res, err
			}
			res.Restored++
		default:
			// The folder is there again: put back only what is missing in it.
			err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
				if err != nil || p == src {
					return err
				}
				rel, _ := filepath.Rel(src, p)
				to := filepath.Join(t.Path, rel)
				if _, err := os.Lstat(to); err == nil {
					if !d.IsDir() {
						res.Kept++
					}
					return nil
				}
				if err := clone(p, to); err != nil {
					return err
				}
				if d.IsDir() {
					res.Restored += countFiles(to)
					return filepath.SkipDir
				}
				res.Restored++
				return nil
			})
			if err != nil {
				return res, err
			}
		}
		unstage(t.Path)
		if progress != nil {
			progress(res.Restored)
		}
	}
	e.Restored = time.Now()
	return res, Save(*e)
}

// unstage takes back a deletion that git rm staged for path, so Git sees the
// files as they were.
func unstage(path string) {
	root := gitRoot(filepath.Dir(path))
	if root == "" {
		return
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return
	}
	if len(git(root, "diff", "--cached", "--name-only", "--diff-filter=D", "--", rel)) > 0 {
		git(root, "reset", "-q", "--", rel)
	}
}

func countFiles(dir string) int {
	n := 0
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}
