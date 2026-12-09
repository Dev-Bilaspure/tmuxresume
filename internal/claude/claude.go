package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type Session struct {
	PID  int    `json:"pid"`
	ID   string `json:"sessionId"`
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

func ConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func Running(configDir string) (map[int]Session, error) {
	files, err := filepath.Glob(filepath.Join(configDir, "sessions", "*.json"))
	if err != nil {
		return nil, err
	}
	sessions := map[int]Session{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s Session
		if json.Unmarshal(data, &s) != nil || s.PID == 0 || !ValidID(s.ID) {
			continue
		}
		sessions[s.PID] = s
	}
	return sessions, nil
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func ValidID(id string) bool {
	return uuid.MatchString(id)
}

func TranscriptExists(configDir, id string) bool {
	if !ValidID(id) {
		return false
	}
	matches, _ := filepath.Glob(filepath.Join(configDir, "projects", "*", id+".jsonl"))
	return len(matches) > 0
}

func IsClaude(args []string) bool {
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

func flags(args []string) []string {
	i := cliIndex(args)
	if i < 0 {
		return nil
	}
	return args[i+1:]
}

func SessionIDFromArgs(args []string) string {
	f := flags(args)
	for i, a := range f {
		name, value, hasValue := strings.Cut(a, "=")
		if name != "-r" && name != "--resume" && name != "--session-id" {
			continue
		}
		if !hasValue && i+1 < len(f) {
			value = f[i+1]
		}
		if ValidID(value) {
			return value
		}
	}
	return ""
}

var (
	valueFlags = []string{"--model", "--permission-mode", "--effort", "--agent", "--add-dir", "--settings", "--mcp-config"}
	boolFlags  = []string{"--dangerously-skip-permissions", "--verbose"}
)

func CarriedFlags(args []string) []string {
	var kept []string
	f := flags(args)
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

func ResumeArgs(id string, flags []string) []string {
	args := []string{"claude", "--resume"}
	if id != "" {
		args = append(args, id)
	}
	return append(args, flags...)
}
