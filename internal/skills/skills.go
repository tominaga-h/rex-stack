// Package skills lists the skills an agent can load, says how often each was
// used and how much context it costs, and puts the chosen ones into the
// agent's prompt.
package skills

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Agent is a coding agent that loads skills.
type Agent string

const (
	Claude Agent = "claude"
	Codex  Agent = "codex"
	Pi     Agent = "pi"
)

// Title is the agent's name, as people know it.
func (a Agent) Title() string {
	switch a {
	case Codex:
		return "Codex"
	case Pi:
		return "pi"
	}
	return "Claude Code"
}

// Mention is how a prompt asks the agent for the skill. Claude Code and pi load
// it only at the start of the prompt; Codex anywhere.
func (a Agent) Mention(name string) string {
	switch a {
	case Codex:
		return "$" + name
	case Pi:
		return "/skill:" + name
	}
	return "/" + name
}

// Skill is one skill the agent can load.
type Skill struct {
	// Name is what the agent knows it by, such as "emil-color" or, for a
	// Claude Code plugin's skill, "figma:figma-use".
	Name        string
	Description string
	// Source is "project", "user", "system", or the plugin that brings it.
	Source string
	Dir    string
	File   string // the SKILL.md
	Bytes  int    // of the SKILL.md
	Files  int    // in the folder, the SKILL.md too
}

// Tokens is about how much context the skill takes when it loads: a token is
// about four bytes of English.
func (s Skill) Tokens() int { return (s.Bytes + 3) / 4 }

// Find lists the skills the agent loads when it runs in cwd. When two have one
// name, the first found wins, as in the agents: the project's, then the
// person's, then the plugins'.
func Find(agent Agent, cwd, home string) []Skill {
	var out []Skill
	seen := map[string]bool{}
	keep := func(s Skill, prefix string) {
		s.Name = prefix + s.Name
		if !seen[s.Name] {
			seen[s.Name] = true
			out = append(out, s)
		}
	}
	add := func(dir, source, prefix string, deep bool) {
		for _, s := range scan(dir, source, deep) {
			keep(s, prefix)
		}
	}
	project := projectDirs(cwd)
	switch agent {
	case Claude:
		for _, d := range project {
			add(filepath.Join(d, ".claude", "skills"), "project", "", false)
		}
		add(filepath.Join(home, ".claude", "skills"), "user", "", false)
		for _, p := range claudePlugins(home, cwd) {
			for _, d := range p.dirs {
				// A folder the plugin names may be one skill.
				if s, ok := read(d, p.name); ok {
					keep(s, p.name+":")
				} else {
					add(d, p.name, p.name+":", false)
				}
			}
		}
	case Codex:
		for _, d := range project {
			add(filepath.Join(d, ".agents", "skills"), "project", "", false)
			add(filepath.Join(d, ".codex", "skills"), "project", "", false)
		}
		add(filepath.Join(home, ".codex", "skills"), "user", "", false)
		add(filepath.Join(home, ".agents", "skills"), "user", "", false)
		add(filepath.Join(home, ".codex", "skills", ".system"), "system", "", false)
		add("/etc/codex/skills", "system", "", false)
	case Pi:
		for _, d := range project {
			add(filepath.Join(d, ".pi", "skills"), "project", "", true)
			add(filepath.Join(d, ".agents", "skills"), "project", "", true)
		}
		add(filepath.Join(home, ".pi", "agent", "skills"), "user", "", true)
		add(filepath.Join(home, ".agents", "skills"), "user", "", true)
	}
	return out
}

// projectDirs are cwd and the folders above it, up to the repository's root.
// Outside a repository, only cwd.
func projectDirs(cwd string) []string {
	if cwd == "" {
		return nil
	}
	var dirs []string
	for d := filepath.Clean(cwd); ; d = filepath.Dir(d) {
		dirs = append(dirs, d)
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return dirs
		}
		if d == filepath.Dir(d) {
			return dirs[:1]
		}
	}
}

// scan reads the skills in dir: each folder in it with a SKILL.md. With deep,
// folders below those count too, as pi reads them.
func scan(dir, source string, deep bool) []Skill {
	var out []Skill
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		// A link to a folder counts as the folder.
		if info, err := os.Stat(sub); err != nil || !info.IsDir() {
			continue
		}
		if s, ok := read(sub, source); ok {
			out = append(out, s)
		} else if deep {
			out = append(out, scan(sub, source, true)...)
		}
	}
	return out
}

// read reads the skill in dir. A skill without a description is left out, as
// the agents leave it out, and so is one that can't be asked for by name.
func read(dir, source string) (Skill, bool) {
	file := filepath.Join(dir, "SKILL.md")
	data, err := os.ReadFile(file)
	if err != nil {
		return Skill{}, false
	}
	meta := frontmatter(string(data))
	if meta["description"] == "" || meta["user-invocable"] == "false" {
		return Skill{}, false
	}
	name := meta["name"]
	if name == "" {
		name = filepath.Base(dir)
	}
	return Skill{
		Name:        name,
		Description: meta["description"],
		Source:      source,
		Dir:         dir,
		File:        file,
		Bytes:       len(data),
		Files:       countFiles(dir),
	}, true
}

// countFiles counts the files a skill brings, up to 999. Folders of
// dependencies don't count.
func countFiles(dir string) int {
	n := 0
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() != ".DS_Store" {
			n++
		}
		if n >= 999 {
			return filepath.SkipAll
		}
		return nil
	})
	return n
}

// Body is the SKILL.md without its frontmatter.
func Body(s Skill) string {
	data, err := os.ReadFile(s.File)
	if err != nil {
		return ""
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if strings.HasPrefix(text, "---\n") {
		if end := strings.Index(text[4:], "\n---"); end >= 0 {
			text = text[4+end+4:]
		}
	}
	return strings.TrimLeft(text, "\n")
}

// frontmatter reads the fields at the top of a SKILL.md, between two "---"
// lines. It knows the YAML that skills use: plain, quoted and block values,
// on one line or more.
func frontmatter(text string) map[string]string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return nil
	}
	lines := strings.Split(text[4:], "\n")
	out := map[string]string{}
	key, block := "", ""
	var parts []string
	flush := func() {
		if key == "" {
			return
		}
		v := strings.TrimSpace(strings.Join(parts, " "))
		if block == "" && len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			if v[0] == '"' {
				v = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, " ").Replace(v[1 : len(v)-1])
			} else {
				v = strings.ReplaceAll(v[1:len(v)-1], "''", "'")
			}
		}
		out[key] = strings.Join(strings.Fields(v), " ")
	}
	for _, line := range lines {
		if strings.TrimRight(line, " ") == "---" {
			break
		}
		if line != "" && line[0] != ' ' && line[0] != '\t' && line[0] != '#' {
			if k, v, ok := strings.Cut(line, ":"); ok {
				flush()
				key, block, parts = strings.TrimSpace(k), "", nil
				v = strings.TrimSpace(v)
				if v != "" && strings.ContainsRune(">|", rune(v[0])) {
					block = v
				} else {
					parts = append(parts, v)
				}
				continue
			}
		}
		if key != "" {
			parts = append(parts, strings.TrimSpace(line))
		}
	}
	flush()
	return out
}

// plugin is an enabled Claude Code plugin, and the folders its skills are in.
type plugin struct {
	name string
	dirs []string
}

// claudePlugins lists the plugins Claude Code turns on in cwd: installed for
// the person, or for a project that holds cwd, and enabled in the settings.
func claudePlugins(home, cwd string) []plugin {
	var installed struct {
		Plugins map[string][]struct {
			Scope       string `json:"scope"`
			ProjectPath string `json:"projectPath"`
			InstallPath string `json:"installPath"`
		} `json:"plugins"`
	}
	data, err := os.ReadFile(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"))
	if err != nil || json.Unmarshal(data, &installed) != nil {
		return nil
	}
	enabled := map[string]bool{}
	settings := []string{filepath.Join(home, ".claude", "settings.json")}
	for _, d := range projectDirs(cwd) {
		settings = append(settings, filepath.Join(d, ".claude", "settings.json"), filepath.Join(d, ".claude", "settings.local.json"))
	}
	for _, f := range settings {
		var s struct {
			EnabledPlugins map[string]bool `json:"enabledPlugins"`
		}
		if data, err := os.ReadFile(f); err == nil && json.Unmarshal(data, &s) == nil {
			for k, v := range s.EnabledPlugins {
				enabled[k] = v
			}
		}
	}
	var out []plugin
	for id, installs := range installed.Plugins {
		if !enabled[id] {
			continue
		}
		for _, in := range installs {
			if in.Scope != "user" && !within(cwd, in.ProjectPath) {
				continue
			}
			name, _, _ := strings.Cut(id, "@")
			out = append(out, plugin{name: manifestName(in.InstallPath, name), dirs: skillDirs(in.InstallPath)})
			break
		}
	}
	return out
}

func within(dir, root string) bool {
	if dir == "" || root == "" {
		return false
	}
	rel, err := filepath.Rel(root, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// pluginManifest is the part of a plugin's plugin.json that says where its
// skills are.
type pluginManifest struct {
	Name   string          `json:"name"`
	Skills json.RawMessage `json:"skills"`
}

func readManifest(root string) pluginManifest {
	var m pluginManifest
	data, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "plugin.json"))
	if err == nil {
		json.Unmarshal(data, &m)
	}
	return m
}

func manifestName(root, fallback string) string {
	if m := readManifest(root); m.Name != "" {
		return m.Name
	}
	return fallback
}

// skillDirs are the folders that hold a plugin's skills: the ones its
// plugin.json names, or its skills folder.
func skillDirs(root string) []string {
	var paths []string
	m := readManifest(root)
	var one string
	var many []string
	if json.Unmarshal(m.Skills, &one) == nil && one != "" {
		paths = []string{one}
	} else if json.Unmarshal(m.Skills, &many) == nil {
		paths = many
	}
	if len(paths) == 0 {
		return []string{filepath.Join(root, "skills")}
	}
	var dirs []string
	for _, p := range paths {
		dirs = append(dirs, filepath.Join(root, p))
	}
	return dirs
}
