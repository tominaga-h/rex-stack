package undo

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/tornikegomareli/rex-stack/internal/rex"
)

// hookInput is what Claude Code sends a PreToolUse hook.
type hookInput struct {
	Cwd       string `json:"cwd"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
}

// waitFor is how long the hook waits for the person. Claude Code's timeout for
// the hook must be longer.
const waitFor = 9 * time.Minute

// Hook reads a Claude Code PreToolUse event from in. If the shell command
// destroys something, it asks the person in a pane over the agent's, and
// writes their decision to out. self is the rexstack command, for the pane.
func Hook(in io.Reader, out io.Writer, self string) error {
	var ev hookInput
	if json.NewDecoder(in).Decode(&ev) != nil || ev.ToolName != "Bash" || ev.ToolInput.Command == "" {
		return nil
	}
	dir := ev.Cwd
	if dir == "" {
		dir, _ = os.Getwd()
	}
	findings := Analyze(ev.ToolInput.Command, dir, os.Environ())
	if len(findings) == 0 {
		return nil
	}
	r := Measure(ev.ToolInput.Command, dir, findings)
	r.Agent = "Claude"
	if r.Level == "safe" {
		return nil
	}
	switch decision := ask(r, self); decision {
	case "copy":
		return decide(out, "allow", "Allowed in Agent Undo, with a copy kept.")
	case "allow":
		return decide(out, "allow", "Allowed in Agent Undo.")
	case "deny":
		return decide(out, "deny", "The person refused this command in Agent Undo, because it "+summary(r)+
			". Do not run it again, or another command that does the same. Ask the person what they want instead.")
	default:
		// No Rex pane to ask in: keep a copy if one helps, and let Claude Code ask.
		note := ""
		if r.Undoable && len(r.Targets) > 0 && Keep(r, nil) == nil {
			Save(Entry{Report: r, Decision: "ask", Decided: time.Now(), Kept: true})
			note = " A copy is kept, so `rexstack undo` can bring the files back."
		}
		return decide(out, "ask", "Agent Undo: this command "+summary(r)+"."+note)
	}
}

func decide(out io.Writer, decision, reason string) error {
	return json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       decision,
		"permissionDecisionReason": reason,
	}})
}

// summary says what a command destroys, in a few words.
func summary(r Report) string {
	var parts []string
	if len(r.Targets) > 0 {
		files := comma(r.Files) + " " + plural(r.Files, "file")
		if r.More {
			files = "more than " + files
		}
		parts = append(parts, "deletes or changes "+files+" ("+size(float64(r.Bytes))+")")
	}
	if r.Uncommitted > 0 {
		parts = append(parts, fmt.Sprintf("%d with uncommitted changes", r.Uncommitted))
	}
	for _, f := range r.Findings {
		if !f.Undoable {
			parts = append(parts, f.Verb)
		}
	}
	for _, reason := range r.Reasons {
		parts = append(parts, strings.TrimSuffix(strings.ToLower(reason[:1])+reason[1:], "."))
	}
	if len(parts) == 0 {
		return "destroys work"
	}
	return strings.Join(parts, "; ")
}

// ask opens the pane over the agent's pane and waits for the answer. It
// returns "" when there is no Rex pane to ask in.
func ask(r Report, self string) string {
	block := os.Getenv("REX_BLOCK")
	if block == "" {
		return ""
	}
	place, err := rex.Locate(block)
	if err != nil || writePending(r) != nil {
		return ""
	}
	defer os.Remove(pendingReport(r.ID))
	defer os.Remove(pendingAnswer(r.ID))
	if _, err := rex.Float(place, [4]float64{0.12, 0.08, 0.76, 0.84}, "Agent Undo", []string{self, "undo", "ask", r.ID}, true); err != nil {
		return ""
	}
	deadline := time.Now().Add(waitFor)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pendingAnswer(r.ID)); err == nil {
			return strings.TrimSpace(string(data))
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "deny"
}
