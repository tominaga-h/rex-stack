package skills

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"
)

// Use is how often a skill was used, and when last.
type Use struct {
	Count int
	Last  time.Time
}

// Usage says how often the agent used each skill, by name. Claude Code counts
// this itself. For Codex and pi it reads their sessions, which can take a few
// seconds the first time, and keeps what it found in state.
func Usage(agent Agent, home, state string) map[string]Use {
	switch agent {
	case Codex:
		return sessionUsage(filepath.Join(home, ".codex", "sessions"), filepath.Join(state, "usage-codex.json"), codexLine)
	case Pi:
		return sessionUsage(filepath.Join(home, ".pi", "agent", "sessions"), filepath.Join(state, "usage-pi.json"), piLine)
	}
	return claudeUsage(filepath.Join(home, ".claude.json"))
}

// claudeUsage reads the counts Claude Code keeps in ~/.claude.json, for the
// order of its own skill menu.
func claudeUsage(file string) map[string]Use {
	var cfg struct {
		SkillUsage map[string]struct {
			UsageCount int   `json:"usageCount"`
			LastUsedAt int64 `json:"lastUsedAt"`
		} `json:"skillUsage"`
	}
	out := map[string]Use{}
	if data, err := os.ReadFile(file); err == nil && json.Unmarshal(data, &cfg) == nil {
		for name, u := range cfg.SkillUsage {
			out[name] = Use{Count: u.UsageCount, Last: time.UnixMilli(u.LastUsedAt)}
		}
	}
	return out
}

var (
	// Codex puts a skill the prompt names into the turn as <skill><name>X</name>.
	codexSkill = regexp.MustCompile(`<skill>\\n<name>([^<]+)</name>`)
	// pi puts a /skill:X into the turn as <skill name="X" ...>.
	piSkill = regexp.MustCompile(`<skill name=\\"([^"\\]+)\\"`)
	// Codex reads a skill on its own with a command on its SKILL.md.
	skillFile = regexp.MustCompile(`/([^/"\\\s]+)/SKILL\.md`)
	// pi reads one with its read tool.
	piRead = regexp.MustCompile(`"path":"[^"]*/([^/"]+)/SKILL\.md"`)
)

// codexLine finds the skills one line of a Codex session used.
func codexLine(line []byte, found func(string)) {
	if bytes.Contains(line, []byte(`<skill>\n<name>`)) {
		for _, m := range codexSkill.FindAllSubmatch(line, -1) {
			found(string(m[1]))
		}
	}
	// Only a line that is one call: a compacted line holds the whole history,
	// with the list of every skill in it.
	if bytes.Contains(line, []byte(`"type":"response_item","payload":{"type":"function_call"`)) && bytes.Contains(line, []byte("/SKILL.md")) {
		for _, m := range skillFile.FindAllSubmatch(line, -1) {
			found(string(m[1]))
		}
	}
}

// piLine finds the skills one line of a pi session used.
func piLine(line []byte, found func(string)) {
	if bytes.Contains(line, []byte(`<skill name=\"`)) {
		for _, m := range piSkill.FindAllSubmatch(line, -1) {
			found(string(m[1]))
		}
	}
	if bytes.Contains(line, []byte(`"toolCall"`)) && bytes.Contains(line, []byte("/SKILL.md")) {
		for _, m := range piRead.FindAllSubmatch(line, -1) {
			found(string(m[1]))
		}
	}
}

// session is what one session file used, as kept in state: a file that has
// not changed is not read again.
type session struct {
	Size   int64    `json:"size"`
	Mod    int64    `json:"mod"`
	Skills []string `json:"skills,omitempty"`
}

// sessionUsage counts, for each skill, the sessions in root that used it, and
// when the last of them changed.
func sessionUsage(root, cache string, scanLine func([]byte, func(string))) map[string]Use {
	known := map[string]session{}
	if data, err := os.ReadFile(cache); err == nil {
		json.Unmarshal(data, &known)
	}
	type job struct {
		path string
		info fs.FileInfo
	}
	var jobs []job
	now := map[string]session{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".jsonl" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if s, ok := known[p]; ok && s.Size == info.Size() && s.Mod == info.ModTime().UnixNano() {
			now[p] = s
			return nil
		}
		jobs = append(jobs, job{p, info})
		return nil
	})
	var mu sync.Mutex
	work := make(chan job)
	var wg sync.WaitGroup
	for range max(1, runtime.NumCPU()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range work {
				s := session{Size: j.info.Size(), Mod: j.info.ModTime().UnixNano(), Skills: scanFile(j.path, scanLine)}
				mu.Lock()
				now[j.path] = s
				mu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		work <- j
	}
	close(work)
	wg.Wait()
	if len(jobs) > 0 {
		if data, err := json.Marshal(now); err == nil {
			os.MkdirAll(filepath.Dir(cache), 0o700)
			tmp := cache + ".tmp"
			if os.WriteFile(tmp, data, 0o600) == nil {
				os.Rename(tmp, cache)
			}
		}
	}
	out := map[string]Use{}
	for _, s := range now {
		mod := time.Unix(0, s.Mod)
		for _, name := range s.Skills {
			u := out[name]
			u.Count++
			if mod.After(u.Last) {
				u.Last = mod
			}
			out[name] = u
		}
	}
	return out
}

// scanFile lists the skills one session used, each once.
func scanFile(path string, scanLine func([]byte, func(string))) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	seen := map[string]bool{}
	var names []string
	found := func(name string) {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	// A line longer than the buffer comes in pieces.
	var long []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		if err != nil {
			break
		}
		if isPrefix || long != nil {
			long = append(long, chunk...)
			if !isPrefix {
				scanLine(long, found)
				long = nil
			}
			continue
		}
		scanLine(chunk, found)
	}
	return names
}
