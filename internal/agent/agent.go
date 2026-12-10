// Package agent recognises coding agents running in tmux panes and reopens
// their conversations.
package agent

import "github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"

type Process struct {
	PID  int
	Args []string
}

type Agent interface {
	Name() string
	// Find looks through a pane's processes, outermost first, and reports the
	// session the agent has open there and, if known, the session's directory.
	Find(procs []Process) (s snapshot.AgentSession, cwd string, ok bool)
	// Resume returns the command that reopens s. If s can't be reopened
	// exactly, note says what it falls back to.
	Resume(s snapshot.AgentSession) (args []string, note string)
}

func Load() []Agent {
	return []Agent{LoadClaude(ClaudeConfigDir())}
}

func Lookup(agents []Agent, name string) Agent {
	for _, a := range agents {
		if a.Name() == name {
			return a
		}
	}
	return nil
}
