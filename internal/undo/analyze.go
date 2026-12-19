// Package undo is Agent Undo. A hook sees each shell command a coding agent is
// about to run. If the command destroys files or work, a pane shows what it
// would destroy, and the person decides. With their yes, a copy of the files is
// kept first, so one key brings them back.
package undo

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// Finding is one part of a command that destroys something.
type Finding struct {
	// Command is the part as written, such as "rm -rf docs".
	Command string `json:"command"`
	// Verb says what it does, such as "deletes".
	Verb string `json:"verb"`
	// Paths are what it destroys, absolute. A git finding lists the folder it
	// runs in, and Measure finds the files.
	Paths []string `json:"paths,omitempty"`
	// Dir is the folder it runs in.
	Dir string `json:"dir"`
	// Undoable is false for what no copy of local files brings back, such as a
	// force push or a dropped table.
	Undoable bool `json:"undoable"`
	// Unknown lists what could not be worked out, such as a variable that is
	// not set.
	Unknown []string `json:"unknown,omitempty"`
	// Git is the git command and its arguments, for a git finding.
	Git []string `json:"git,omitempty"`
}

// Analyze finds what command destroys, if it runs in dir with the variables in
// env. It never runs anything. A command that does not parse is no finding:
// the shell would refuse it too.
func Analyze(command, dir string, env []string) []Finding {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return nil
	}
	a := &analysis{dir: dir, vars: map[string]string{}, base: expand.ListEnviron(env...)}
	a.walk(file)
	return a.found
}

type analysis struct {
	dir   string
	base  expand.Environ
	vars  map[string]string // set by the command itself
	found []Finding
	depth int
}

func (a *analysis) walk(node syntax.Node) {
	syntax.Walk(node, func(n syntax.Node) bool {
		if call, ok := n.(*syntax.CallExpr); ok {
			a.call(call)
		}
		return true
	})
}

// env is the variables the expansion sees: the command's own, then the
// agent's.
type env struct{ a *analysis }

func (e env) Get(name string) expand.Variable {
	if name == "PWD" {
		return expand.Variable{Set: true, Exported: true, Kind: expand.String, Str: e.a.dir}
	}
	if v, ok := e.a.vars[name]; ok {
		return expand.Variable{Set: true, Exported: true, Kind: expand.String, Str: v}
	}
	return e.a.base.Get(name)
}

func (e env) Each(f func(string, expand.Variable) bool) { e.a.base.Each(f) }

var nameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func isName(s string) bool { return nameRe.MatchString(s) }

// words expands words as the shell would: variables, ~ and globs. It returns
// the fields and what it could not work out.
func (a *analysis) words(ws []*syntax.Word) (fields []string, unknown []string) {
	cfg := &expand.Config{
		Env: env{a},
		// $(pwd) is the folder. Any other command's output is unknown.
		CmdSubst: func(w io.Writer, cs *syntax.CmdSubst) error {
			if len(cs.Stmts) == 1 {
				if call, ok := cs.Stmts[0].Cmd.(*syntax.CallExpr); ok && len(call.Args) == 1 && call.Args[0].Lit() == "pwd" {
					_, err := io.WriteString(w, a.dir)
					return err
				}
			}
			return expand.UnexpectedCommandError{Node: cs}
		},
		ReadDir2: func(d string) ([]os.DirEntry, error) {
			if !filepath.IsAbs(d) {
				d = filepath.Join(a.dir, d)
			}
			return os.ReadDir(d)
		},
	}
	for _, w := range ws {
		fs, err := expand.Fields(cfg, w)
		if err != nil {
			var subst expand.UnexpectedCommandError
			if errors.As(err, &subst) {
				unknown = append(unknown, "the output of a command, "+short(printWord(w)))
			} else {
				unknown = append(unknown, short(printWord(w)))
			}
			continue
		}
		fields = append(fields, fs...)
	}
	// The variables the words name, and that have no value.
	var unset []string
	for _, w := range ws {
		syntax.Walk(w, func(n syntax.Node) bool {
			// ${X:-default} and its kin have a value when X has none.
			if pe, ok := n.(*syntax.ParamExp); ok && pe.Param != nil && pe.Exp == nil {
				name := pe.Param.Value
				if isName(name) && !cfg.Env.Get(name).IsSet() && !slices.Contains(unset, name) {
					unset = append(unset, name)
				}
			}
			return true
		})
	}
	for _, name := range unset {
		unknown = append(unknown, "$"+name+" is not set")
	}
	return fields, unknown
}

func printWord(w *syntax.Word) string {
	var b strings.Builder
	syntax.NewPrinter().Print(&b, w)
	return b.String()
}

func short(s string) string {
	if len(s) > 60 {
		return s[:57] + "..."
	}
	return s
}

func (a *analysis) abs(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(a.dir, p)
}

func (a *analysis) call(call *syntax.CallExpr) {
	// Assignments alone set variables for what comes later.
	if len(call.Args) == 0 {
		for _, as := range call.Assigns {
			if as.Value != nil && as.Name != nil {
				if fs, unknown := a.words([]*syntax.Word{as.Value}); len(unknown) == 0 {
					a.vars[as.Name.Value] = strings.Join(fs, " ")
				}
			}
		}
		return
	}
	args, unknown := a.words(call.Args)
	if len(args) == 0 {
		return
	}
	var b strings.Builder
	syntax.NewPrinter().Print(&b, call)
	text := short(strings.TrimSpace(b.String()))
	args = unwrap(args)
	if len(args) == 0 {
		return
	}
	add := func(f Finding) {
		f.Command, f.Dir = text, a.dir
		f.Unknown = append(f.Unknown, unknown...)
		a.found = append(a.found, f)
	}
	name := filepath.Base(args[0])
	switch name {
	case "cd":
		if len(args) > 1 && len(unknown) == 0 {
			a.dir = a.abs(args[1])
		} else if len(args) == 1 {
			a.dir, _ = os.UserHomeDir()
		}
	case "export":
		for _, kv := range args[1:] {
			if k, v, ok := strings.Cut(kv, "="); ok {
				a.vars[k] = v
			}
		}
	case "rm", "unlink", "shred", "srm":
		paths := operands(args[1:])
		if len(paths) == 0 && len(unknown) == 0 {
			return
		}
		add(Finding{Verb: "deletes", Paths: a.absAll(paths), Undoable: true})
	case "find":
		if f, ok := a.find(args[1:]); ok {
			add(f)
		}
	case "xargs":
		if rest := operands(args[1:]); len(rest) > 0 && slices.Contains([]string{"rm", "unlink", "shred"}, filepath.Base(rest[0])) {
			add(Finding{Verb: "deletes", Undoable: true, Unknown: []string{"the files xargs reads from its input"}})
		}
	case "mv":
		paths := operands(args[1:])
		if len(paths) >= 2 {
			dest := a.abs(paths[len(paths)-1])
			if info, err := os.Stat(dest); err == nil && info.Mode().IsRegular() {
				add(Finding{Verb: "overwrites", Paths: []string{dest}, Undoable: true})
			}
		}
	case "git":
		if f, ok := a.git(args[1:]); ok {
			add(f)
		}
	case "sh", "bash", "zsh", "dash":
		// A script given as text is read as one more command.
		for i, arg := range args[1:] {
			if arg == "-c" && i+2 < len(args) && a.depth < 3 {
				a.depth++
				file, err := syntax.NewParser().Parse(strings.NewReader(args[i+2]), "")
				if err == nil {
					a.walk(file)
				}
				a.depth--
				break
			}
		}
	default:
		if verb := lasting(name, args[1:]); verb != "" {
			add(Finding{Verb: verb, Undoable: false})
		}
	}
}

func (a *analysis) absAll(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = a.abs(p)
	}
	return out
}

// unwrap drops commands that run the command after them, such as sudo and env.
func unwrap(args []string) []string {
	for len(args) > 0 {
		switch filepath.Base(args[0]) {
		case "sudo", "doas":
			args = args[1:]
			for len(args) > 0 && strings.HasPrefix(args[0], "-") {
				if args[0] == "-u" || args[0] == "-g" {
					args = args[1:]
				}
				args = args[1:]
			}
		case "command", "builtin", "nohup", "time", "exec":
			args = args[1:]
		case "nice":
			args = args[1:]
			if len(args) > 1 && args[0] == "-n" {
				args = args[2:]
			}
		case "env":
			args = args[1:]
			for len(args) > 0 && (strings.Contains(args[0], "=") || strings.HasPrefix(args[0], "-")) {
				args = args[1:]
			}
		default:
			return args
		}
	}
	return args
}

// operands are the arguments that are not options. "--" ends the options.
func operands(args []string) []string {
	var out []string
	for i, arg := range args {
		if arg == "--" {
			return append(out, args[i+1:]...)
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			out = append(out, arg)
		}
	}
	return out
}

// find deletes when it has -delete, or runs rm on what it finds.
func (a *analysis) find(args []string) (Finding, bool) {
	deletes := slices.Contains(args, "-delete")
	for i, arg := range args {
		if (arg == "-exec" || arg == "-execdir" || arg == "-ok") && i+1 < len(args) {
			if n := filepath.Base(args[i+1]); n == "rm" || n == "unlink" {
				deletes = true
			}
		}
	}
	if !deletes {
		return Finding{}, false
	}
	var roots []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") || arg == "(" || arg == "!" {
			break
		}
		roots = append(roots, a.abs(arg))
	}
	if len(roots) == 0 {
		roots = []string{a.dir}
	}
	return Finding{Verb: "deletes files it finds in", Paths: roots, Undoable: true}, true
}

// git finds the git commands that throw away work.
func (a *analysis) git(args []string) (Finding, bool) {
	dir := a.dir
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch {
		case args[0] == "-C" && len(args) > 1:
			dir = a.abs(args[1])
			args = args[1:]
		case args[0] == "-c" && len(args) > 1:
			args = args[1:]
		}
		args = args[1:]
	}
	if len(args) == 0 {
		return Finding{}, false
	}
	sub, rest := args[0], args[1:]
	has := func(long string, short byte) bool {
		for _, r := range rest {
			if r == "--" {
				return false
			}
			if r == long || (short != 0 && strings.HasPrefix(r, "-") && !strings.HasPrefix(r, "--") && strings.IndexByte(r, short) > 0) {
				return true
			}
		}
		return false
	}
	gitFinding := func(verb string) (Finding, bool) {
		return Finding{Verb: verb, Paths: []string{dir}, Undoable: true, Git: args}, true
	}
	switch sub {
	case "rm":
		// git rm deletes the files too, unless --cached keeps them.
		if has("--cached", 0) {
			return Finding{}, false
		}
		var paths []string
		for _, p := range operands(rest) {
			paths = append(paths, filepath.Join(dir, p))
		}
		if len(paths) == 0 {
			return Finding{}, false
		}
		return Finding{Verb: "deletes", Paths: paths, Undoable: true}, true
	case "clean":
		if has("--force", 'f') && !has("--dry-run", 'n') {
			return gitFinding("deletes the files Git does not track in")
		}
	case "reset":
		if has("--hard", 0) {
			return gitFinding("throws away the uncommitted changes in")
		}
	case "checkout":
		if has("--force", 'f') || slices.Contains(rest, "--") || slices.Contains(rest, ".") {
			return gitFinding("throws away the uncommitted changes in")
		}
	case "restore":
		if !(has("--staged", 'S') && !has("--worktree", 'W')) {
			return gitFinding("throws away the uncommitted changes in")
		}
	case "stash":
		if len(rest) > 0 && (rest[0] == "drop" || rest[0] == "clear") {
			return Finding{Verb: "throws away stashed changes", Undoable: false}, true
		}
	case "push":
		for _, r := range rest {
			if r == "--force" || r == "-f" || strings.HasPrefix(r, "--force-with-lease") || strings.HasPrefix(r, "+") {
				return Finding{Verb: "rewrites the history of the remote branch", Undoable: false}, true
			}
		}
	}
	return Finding{}, false
}

var sqlDestroys = regexp.MustCompile(`(?i)\b(drop\s+(table|database|schema)|truncate\s|delete\s+from)\b`)

// lasting says what a command destroys that no copy of local files brings
// back, or "" if it is not one of them.
func lasting(name string, args []string) string {
	joined := strings.Join(args, " ")
	switch name {
	case "terraform", "tofu":
		if slices.Contains(args, "destroy") || (slices.Contains(args, "apply") && slices.Contains(args, "-destroy")) {
			return "destroys the infrastructure Terraform manages"
		}
	case "kubectl":
		if slices.Contains(args, "delete") {
			return "deletes Kubernetes resources"
		}
	case "docker", "podman":
		if strings.Contains(joined, "system prune") || strings.Contains(joined, "volume rm") || strings.Contains(joined, "volume prune") {
			return "deletes container data"
		}
	case "dd":
		for _, a := range args {
			if strings.HasPrefix(a, "of=/dev/") {
				return "writes over a disk"
			}
		}
	case "diskutil":
		if strings.Contains(strings.ToLower(joined), "erase") || strings.Contains(joined, "partitionDisk") {
			return "erases a disk"
		}
	case "psql", "mysql", "sqlite3", "duckdb", "mariadb", "clickhouse-client":
		if sqlDestroys.MatchString(joined) {
			return "deletes data from a database"
		}
	case "dropdb":
		return "deletes a database"
	case "redis-cli":
		if strings.Contains(strings.ToLower(joined), "flushall") || strings.Contains(strings.ToLower(joined), "flushdb") {
			return "deletes every key in Redis"
		}
	case "prisma":
		if strings.Contains(joined, "migrate reset") || strings.Contains(joined, "--force-reset") {
			return "resets a database"
		}
	case "supabase":
		if strings.Contains(joined, "db reset") {
			return "resets a database"
		}
	case "rails", "rake":
		if strings.Contains(joined, "db:drop") || strings.Contains(joined, "db:reset") {
			return "deletes a database"
		}
	case "aws":
		if (strings.Contains(joined, "s3 rm") && strings.Contains(joined, "--recursive")) || strings.Contains(joined, "s3 rb") {
			return "deletes files in S3"
		}
	}
	if strings.HasPrefix(name, "mkfs") {
		return "formats a disk"
	}
	return ""
}
