// Package agent recognises coding agents running in tmux panes and reopens
// their conversations.
package agent

import (
	"regexp"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

type Process struct {
	PID  int
	Args []string
}

// Pane is what an agent gets to look at: the processes in a tmux pane,
// outermost first, and the pane's directory and title.
type Pane struct {
	Procs []Process
	Cwd   string
	Title string
}

type Agent interface {
	Name() string
	// Find reports the session the agent has open in a pane and, if known,
	// the session's directory.
	Find(p Pane) (s snapshot.AgentSession, cwd string, ok bool)
	// Resume returns the command that reopens s. If s can't be reopened
	// exactly, note says what it falls back to.
	Resume(s snapshot.AgentSession) (args []string, note string)
}

func Load() []Agent {
	return []Agent{LoadClaude(ClaudeConfigDir()), &Codex{Dir: CodexHome()}, openCode}
}

func Lookup(agents []Agent, name string) Agent {
	for _, a := range agents {
		if a.Name() == name {
			return a
		}
	}
	return nil
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validID(id string) bool {
	return uuid.MatchString(id)
}
