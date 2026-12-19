package skills

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/tornikegomareli/rex-stack/internal/rex"
)

// Target is the pane the chosen skills go to, and the agent that runs in it.
type Target struct {
	Session, Block string
	// Agent is "" when no agent runs in the pane.
	Agent Agent
	Cwd   string
}

// Detect finds the agent that runs in block.
func Detect(block string) (Target, error) {
	place, err := rex.Locate(block)
	if err != nil {
		return Target{}, err
	}
	var proc struct {
		Foreground struct {
			Name        string `json:"name"`
			Argv0       string `json:"argv0"`
			InvokedPath string `json:"invoked_path"`
			Cwd         string `json:"cwd"`
		} `json:"foreground"`
	}
	if err := rex.Call(place.Session, rex.Terminal+".process", map[string]any{"block_id": block}, &proc); err != nil {
		return Target{}, err
	}
	f := proc.Foreground
	return Target{Session: place.Session, Block: block, Agent: agentOf(f.Argv0, f.Name, f.InvokedPath), Cwd: f.Cwd}, nil
}

// agentOf names the agent a process is. Claude Code's program is named for its
// version, and pi runs in node, so the name it was started by comes first.
func agentOf(names ...string) Agent {
	for _, n := range names {
		switch filepath.Base(n) {
		case "claude":
			return Claude
		case "codex":
			return Codex
		case "pi":
			return Pi
		}
	}
	return ""
}

// Prompt is the text that asks the agent for the skills, in the order given.
func (a Agent) Prompt(names []string) string {
	words := make([]string, len(names))
	for i, n := range names {
		words[i] = a.Mention(n)
	}
	return strings.Join(words, " ") + " "
}

// Insert puts the skills into the agent's prompt and focuses its pane. Claude
// Code and pi load a skill only at the start of the prompt, so the cursor goes
// there first; Codex takes one anywhere, so it stays.
func (t Target) Insert(names []string) error {
	if t.Agent == "" {
		return errors.New("no agent runs in that pane")
	}
	if t.Agent != Codex {
		if err := t.toStart(); err != nil {
			return err
		}
	}
	if err := rex.Input(t.Session, t.Block, rex.Part{Paste: t.Agent.Prompt(names)}); err != nil {
		return err
	}
	return rex.Focus(t.Session, t.Block)
}

// toStart moves the cursor to the start of the prompt. Up moves it one row,
// but on the first row it brings back an older prompt instead, so it reads
// where the cursor is after each step and stops on the first row. Then home
// goes to its start.
func (t Target) toStart() error {
	rows, err := t.rowsAbove()
	if err != nil {
		return err
	}
	for rows > 0 {
		if err := rex.Input(t.Session, t.Block, rex.Part{Key: "up"}); err != nil {
			return err
		}
		// Wait for the agent to draw the cursor one row up.
		moved := false
		for range 30 {
			time.Sleep(15 * time.Millisecond)
			now, err := t.rowsAbove()
			if err != nil {
				return err
			}
			if now < rows {
				rows, moved = now, true
				break
			}
		}
		if !moved {
			break
		}
	}
	return rex.Input(t.Session, t.Block, rex.Part{Key: "home"})
}

// rowsAbove counts the prompt's rows above the cursor. The prompt starts on
// the row under the last line of ─ above the cursor, which tops the prompt box
// in Claude Code and in pi. It is -1 when there is no such line.
func (t Target) rowsAbove() (int, error) {
	var out struct {
		Content string `json:"content"`
	}
	err := rex.Call(t.Session, rex.Terminal+".format", map[string]any{
		"block_id": t.Block,
		"args":     map[string]any{"area": map[string]any{"from": map[string]any{"tag": "active", "x": 0, "y": 0}, "to": "cursor"}},
	}, &out)
	if err != nil {
		return 0, err
	}
	return promptRows(out.Content), nil
}

// promptRows reads the screen up to the cursor, and counts the prompt's rows
// above the cursor's.
func promptRows(screen string) int {
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 2; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "──") {
			return len(lines) - 1 - (i + 1)
		}
	}
	return -1
}
