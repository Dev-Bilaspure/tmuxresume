// Package agent recognises coding agents running in tmux panes and reopens
// their conversations.
package agent

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

type Process struct {
	PID  int
	Args []string
}

// Pane is what an agent gets to look at: its own process followed by the
// processes under it, and the pane's directory and title.
type Pane struct {
	Procs []Process
	Cwd   string
	Title string
}

type Agent interface {
	Name() string
	// Runs reports whether a command line is an interactive session of the
	// agent, as opposed to a one-off command such as `claude -p`.
	Runs(args []string) bool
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

// keepFlags returns the flags in args that are worth bringing to a resumed
// session, with their values. It also runs on restore, so an edited snapshot
// can't add others. Inline JSON is left out, since it can define commands.
func keepFlags(args, bools, values []string) []string {
	var kept []string
	for i := 0; i < len(args); i++ {
		name, value, hasValue := strings.Cut(args[i], "=")
		switch {
		case slices.Contains(bools, name):
			kept = append(kept, args[i])
		case !slices.Contains(values, name):
		case hasValue && !inlineJSON(value):
			kept = append(kept, args[i])
		case !hasValue && i+1 < len(args):
			if !inlineJSON(args[i+1]) {
				kept = append(kept, args[i], args[i+1])
			}
			i++
		}
	}
	return kept
}

func inlineJSON(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), "{")
}

// words returns the arguments that aren't flags or the values of flags.
func words(args, valueFlags []string) []string {
	var words []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case !strings.HasPrefix(a, "-"):
			words = append(words, a)
		case strings.Contains(a, "="):
		case slices.Contains(valueFlags, a):
			i++
		}
	}
	return words
}
