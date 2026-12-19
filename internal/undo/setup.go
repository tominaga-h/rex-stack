package undo

import (
	"os"
	"strings"

	"github.com/tornikegomareli/rex-stack/internal/resume"
)

// Setup adds the PreToolUse hook to Claude Code's user settings, after saving a
// copy of the file. Claude Code waits for the hook while the person decides.
func Setup(self string) ([]string, error) {
	line, err := resume.EditSettings(func(raw []byte) ([]byte, bool, error) {
		return resume.AddHook(raw, []string{"PreToolUse"}, "Bash", quote(self)+" undo hook", int(waitFor.Seconds())+60)
	})
	if err != nil {
		return nil, err
	}
	return []string{line, "Claude Code sessions that start now ask Agent Undo before they destroy files"}, nil
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Try shows the pane for a command, as the hook would, without running the
// command. Keeping a copy keeps one, and it shows in Agent Undo.
func Try(command string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	findings := Analyze(command, dir, os.Environ())
	if len(findings) == 0 {
		os.Stdout.WriteString("Nothing to undo: this command destroys nothing here.\n")
		return nil
	}
	r := Measure(command, dir, findings)
	r.Agent = "Claude"
	if err := writePending(r); err != nil {
		return err
	}
	defer os.Remove(pendingReport(r.ID))
	defer os.Remove(pendingAnswer(r.ID))
	return Ask(r.ID)
}
