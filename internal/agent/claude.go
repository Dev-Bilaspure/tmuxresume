package agent

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

// Claude finds Claude Code through the <config>/sessions/<pid>.json file each
// instance keeps, falling back to the session id on its command line.
type Claude struct {
	Dir     string
	running map[int]ClaudeSession
}

type ClaudeSession struct {
	PID        int    `json:"pid"`
	ID         string `json:"sessionId"`
	Name       string `json:"name"`
	NameSource string `json:"nameSource"`
	Cwd        string `json:"cwd"`
	Kind       string `json:"kind"`
}

func ClaudeConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func LoadClaude(dir string) *Claude {
	running, _ := RunningClaude(dir)
	return &Claude{Dir: dir, running: running}
}

func RunningClaude(dir string) (map[int]ClaudeSession, error) {
	files, err := filepath.Glob(filepath.Join(dir, "sessions", "*.json"))
	if err != nil {
		return nil, err
	}
	sessions := map[int]ClaudeSession{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s ClaudeSession
		if json.Unmarshal(data, &s) != nil || s.PID == 0 || !validID(s.ID) || s.Kind != "" && s.Kind != "interactive" {
			continue
		}
		if s.NameSource == "derived" {
			s.Name = ""
		}
		sessions[s.PID] = s
	}
	return sessions, nil
}

func (c *Claude) Name() string { return "claude" }

func (c *Claude) Runs(args []string) bool {
	i := cliIndex(args)
	if i < 0 {
		return false
	}
	f := args[i+1:]
	if slices.Contains(f, "-p") || slices.Contains(f, "--print") {
		return false
	}
	return len(f) == 0 || !slices.Contains(claudeOneShot, f[0])
}

var claudeOneShot = []string{"mcp", "config", "doctor", "update", "install", "setup-token", "migrate-installer", "plugin", "auth"}

func (c *Claude) Find(pane Pane) (snapshot.AgentSession, string, bool) {
	p := pane.Procs[0]
	if s, ok := c.running[p.PID]; ok {
		session := claudeSession(s.ID, s.Name, p.Args)
		session.New = !c.transcriptExists(s.ID)
		return session, s.Cwd, true
	}
	return claudeSession(sessionIDFromArgs(p.Args), "", p.Args), "", true
}

func (c *Claude) Resume(s snapshot.AgentSession) ([]string, string) {
	if s.New {
		return append([]string{"claude"}, carriedFlags(append([]string{"claude"}, s.Flags...))...), ""
	}
	args := []string{"claude", "--resume"}
	var note string
	switch {
	case s.ID == "":
	case !c.transcriptExists(s.ID):
		note = fmt.Sprintf("Claude session %s has no transcript any more, opening the picker instead", cmp.Or(s.Name, s.ID))
	default:
		args = append(args, s.ID)
	}
	return append(args, carriedFlags(append([]string{"claude"}, s.Flags...))...), note
}

func (c *Claude) transcriptExists(id string) bool {
	if !validID(id) {
		return false
	}
	matches, _ := filepath.Glob(filepath.Join(c.Dir, "projects", "*", id+".jsonl"))
	return len(matches) > 0
}

func claudeSession(id, name string, args []string) snapshot.AgentSession {
	return snapshot.AgentSession{Tool: "claude", ID: id, Name: name, Flags: carriedFlags(args)}
}

func cliIndex(args []string) int {
	switch {
	case len(args) > 0 && filepath.Base(args[0]) == "claude":
		return 0
	case len(args) > 1 && slices.Contains([]string{"node", "bun", "deno"}, filepath.Base(args[0])) &&
		(filepath.Base(args[1]) == "claude" || strings.HasSuffix(args[1], "cli.js") && strings.Contains(args[1], "claude-code")):
		return 1
	}
	return -1
}

func cliFlags(args []string) []string {
	i := cliIndex(args)
	if i < 0 {
		return nil
	}
	return args[i+1:]
}

func sessionIDFromArgs(args []string) string {
	f := cliFlags(args)
	for i, a := range f {
		name, value, hasValue := strings.Cut(a, "=")
		if name != "-r" && name != "--resume" && name != "--session-id" {
			continue
		}
		if !hasValue && i+1 < len(f) {
			value = f[i+1]
		}
		if validID(value) {
			return value
		}
	}
	return ""
}

var (
	claudeValueFlags = []string{"--model", "--permission-mode", "--effort", "--agent", "--add-dir", "--settings", "--mcp-config"}
	claudeBoolFlags  = []string{"--dangerously-skip-permissions", "--verbose"}
)

func carriedFlags(args []string) []string {
	return keepFlags(cliFlags(args), claudeBoolFlags, claudeValueFlags)
}
