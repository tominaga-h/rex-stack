// Package tui opens a TUI that an agent wrote as a json-render spec, in a Rex
// pane beside the agent, and serves it to that agent over MCP. The drawing
// and the MCP server are in tui/app.ts, which runs on Node.js.
package tui

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tornikegomareli/rex-stack/internal/rex"
)

// server is the MCP server's name in Claude Code.
const server = "rex-tui"

//go:embed SKILL.md
var skill string

// examples are the TUIs that the skill starts from.
//
//go:embed examples
var examples embed.FS

// node returns the command that runs app.ts.
func node(args ...string) (*exec.Cmd, error) {
	bin, err := exec.LookPath("node")
	if err != nil {
		return nil, errors.New("rexstack tui needs Node.js 24 or later")
	}
	dir, err := appDir()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err != nil {
		return nil, fmt.Errorf("run npm ci in %s", dir)
	}
	exe, err := executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin, append([]string{filepath.Join(dir, "app.ts")}, args...)...)
	// app.ts runs rexstack tui terminal and pixels.
	cmd.Env = append(os.Environ(), "REXSTACK="+exe)
	return cmd, nil
}

// appDir is the folder of app.ts. With every part of rex-stack, it is the tui
// folder beside the bin folder of rexstack; with the TUI part alone, it holds
// the bin folder.
func appDir() (string, error) {
	exe, err := executable()
	if err != nil {
		return "", err
	}
	plugin := filepath.Dir(filepath.Dir(exe))
	dir := filepath.Join(plugin, "tui")
	if _, err := os.Stat(filepath.Join(dir, "app.ts")); err != nil {
		dir = plugin
	}
	return dir, nil
}

func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// name is the TUI's name for MCP. It comes from the agent's pane, so an agent
// reaches only the TUI it opened.
func name(block string) string {
	return server + "-" + block
}

// Open checks a spec, opens it in a pane to the right of the agent's pane,
// and writes the outcome when the TUI closes.
func Open(spec string, out io.Writer) error {
	block := os.Getenv("REX_BLOCK")
	if block == "" {
		return errors.New("run it in a Rex pane")
	}
	spec, err := filepath.Abs(spec)
	if err != nil {
		return err
	}
	check, err := node("check", spec)
	if err != nil {
		return err
	}
	check.Stderr = os.Stderr
	b, err := check.Output()
	if err != nil {
		return errors.New("the spec has the problems above")
	}
	// check prints the pictures of the spec.
	var found struct {
		Pictures []struct {
			Src           string
			Width, Height int
		} `json:"pictures"`
		Wide bool `json:"wide"` // a dashboard
	}
	if err := json.Unmarshal(b, &found); err != nil {
		return fmt.Errorf("app.ts check: %v", err)
	}
	var problems []string
	for _, p := range found.Pictures {
		if err := CheckPicture(p.Src); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "\n"))
	}
	// Starts the pictures now, while the pane opens. The pane asks for the
	// same pictures and waits for these.
	if err := ensureSheet(); err != nil {
		return err
	}
	for _, p := range found.Pictures {
		go Pixels(p.Src, p.Width, p.Height)
	}
	place, err := rex.Locate(block)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "rex-tui-*.json")
	if err != nil {
		return err
	}
	result := f.Name()
	f.Close()
	defer os.Remove(result)
	show, err := node("show", name(block), spec, result)
	if err != nil {
		return err
	}
	// Rex draws pictures with the kitty graphics protocol's placeholders, as
	// Ghostty does, and tui draws them only for TERM xterm-ghostty or
	// xterm-kitty with true color. TERM changes nothing else in tui. Rex starts
	// the pane, so the pane gets REXSTACK, the last of show.Env, here too.
	args := append([]string{"/usr/bin/env", "TERM=xterm-ghostty", "COLORTERM=truecolor", show.Env[len(show.Env)-1]}, show.Args...)
	pane, err := rex.Split(place.Session, block, "tui", args, true)
	if err != nil {
		return err
	}
	// Pictures and dashboards need room: a TUI with pictures takes 60% of the
	// space it shares with the agent's pane, and a dashboard 65%.
	if len(found.Pictures) > 0 || found.Wide {
		ratio := 0.4
		if found.Wide {
			ratio = 0.35
		}
		rex.Call(place.Session, "session.resize_pane", map[string]any{
			"session_id": place.Session, "direction": "horizontal",
			"before_block_id": block, "after_block_id": pane, "ratio": ratio,
		}, nil)
	}
	// The TUI writes its outcome, then exits, and Rex closes its pane.
	for {
		time.Sleep(300 * time.Millisecond)
		_, gone := rex.Locate(pane)
		if b, _ := os.ReadFile(result); len(b) > 0 {
			_, err := fmt.Fprintln(out, string(b))
			return err
		}
		if errors.Is(gone, rex.ErrNoBlock) {
			return errors.New("the pane closed with no outcome")
		}
	}
}

// MCP runs the MCP server for the TUI that this agent's pane opened. Claude
// Code starts it, and it has the agent's REX_BLOCK.
func MCP() error {
	cmd, err := node("mcp", name(os.Getenv("REX_BLOCK")))
	if err != nil {
		return err
	}
	return syscall.Exec(cmd.Path, cmd.Args, os.Environ())
}

// Prompt writes how to write a spec.
func Prompt() error {
	cmd, err := node("prompt")
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// Setup adds the MCP server to Claude Code for every project, and the skill
// that says how to use it.
func Setup(bin string) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	var lines []string
	if has, err := hasServer(filepath.Join(home, ".claude.json")); err != nil {
		return nil, err
	} else if has {
		lines = append(lines, "Claude Code has the "+server+" MCP server")
	} else {
		add := exec.Command("claude", "mcp", "add", "--scope", "user", server, "--", bin, "tui", "mcp")
		if b, err := add.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("claude mcp add: %s", strings.TrimSpace(string(b)))
		}
		lines = append(lines, "added the "+server+" MCP server to Claude Code")
	}
	dir := filepath.Join(home, ".claude", "skills", server)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	fill := strings.NewReplacer("REXSTACK", "'"+bin+"'", "REXCSS", SheetPath(), "EXAMPLES", filepath.Join(dir, "examples")).Replace
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(fill(skill)), 0o644); err != nil {
		return nil, err
	}
	// The examples' pages link the style sheet, so it must exist.
	if err := ensureSheet(); err != nil {
		return nil, err
	}
	err = fs.WalkDir(examples, "examples", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := examples.ReadFile(path)
		if err != nil {
			return err
		}
		to := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		return os.WriteFile(to, []byte(fill(string(b))), 0o644)
	})
	if err != nil {
		return nil, err
	}
	return append(lines, "wrote the skill "+filepath.Join(dir, "SKILL.md"), "wrote its examples in "+filepath.Join(dir, "examples")), nil
}

func hasServer(config string) (bool, error) {
	b, err := os.ReadFile(config)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var c struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return false, err
	}
	_, ok := c.MCPServers[server]
	return ok, nil
}
