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
		if json.Unmarshal(data, &s) != nil || s.PID == 0 || !validID(s.ID) {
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

func (c *Claude) Find(pane Pane) (snapshot.AgentSession, string, bool) {
	for _, p := range pane.Procs {
		if s, ok := c.running[p.PID]; ok {
			session := claudeSession(s.ID, s.Name, p.Args)
			session.New = !c.transcriptExists(s.ID)
			return session, s.Cwd, true
		}
	}
	for _, p := range pane.Procs {
		if isClaude(p.Args) {
			return claudeSession(sessionIDFromArgs(p.Args), "", p.Args), "", true
		}
	}
	return snapshot.AgentSession{}, "", false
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

func isClaude(args []string) bool {
	return cliIndex(args) >= 0
}

func cliIndex(args []string) int {
	switch {
	case len(args) > 0 && filepath.Base(args[0]) == "claude":
		return 0
	case len(args) > 1 && strings.HasSuffix(args[1], "cli.js") && strings.Contains(args[1], "claude-code"):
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
	valueFlags = []string{"--model", "--permission-mode", "--effort", "--agent", "--add-dir", "--settings", "--mcp-config"}
	boolFlags  = []string{"--dangerously-skip-permissions", "--verbose"}
)

// carriedFlags also runs on restore, so an edited snapshot can't add flags.
func carriedFlags(args []string) []string {
	var kept []string
	f := cliFlags(args)
	for i := 0; i < len(f); i++ {
		name, _, hasValue := strings.Cut(f[i], "=")
		switch {
		case slices.Contains(boolFlags, name):
			kept = append(kept, f[i])
		case slices.Contains(valueFlags, name) && hasValue:
			kept = append(kept, f[i])
		case slices.Contains(valueFlags, name) && i+1 < len(f):
			kept = append(kept, f[i], f[i+1])
			i++
		}
	}
	return kept
}
