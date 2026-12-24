package snapshot

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"time"
)

const Version = 2

type Snapshot struct {
	Version int    `json:"version"`
	Session string `json:"session"`
	Origin  string `json:"origin,omitempty"`
	// Instance is the running session it was taken from, within which
	// window and pane ids are unique.
	Instance string `json:"instance,omitempty"`
	// Group identifies the session group it was in. Sessions in a group
	// share their windows, and each shows one of them.
	Group   string    `json:"group,omitempty"`
	Host    string    `json:"host,omitempty"`
	SavedAt time.Time `json:"saved_at"`
	Windows []Window  `json:"windows"`
}

type Window struct {
	ID         string `json:"id,omitempty"`
	Index      int    `json:"index"`
	Name       string `json:"name"`
	AutoRename bool   `json:"auto_rename,omitempty"`
	Layout     string `json:"layout"`
	Active     bool   `json:"active,omitempty"`
	Zoomed     bool   `json:"zoomed,omitempty"`
	// Link identifies a window linked into more than one session, which
	// each of their snapshots lists.
	Link  string `json:"link,omitempty"`
	Panes []Pane `json:"panes"`
}

type Pane struct {
	ID      string  `json:"id,omitempty"`
	Index   int     `json:"index"`
	Cwd     string  `json:"cwd"`
	Active  bool    `json:"active,omitempty"`
	Program Program `json:"program"`
}

type Kind string

const (
	Shell   Kind = "shell"
	Agent   Kind = "agent"
	Command Kind = "command"
)

type Program struct {
	Kind    Kind          `json:"kind"`
	Command []string      `json:"command,omitempty"`
	Agent   *AgentSession `json:"agent,omitempty"`
}

// AgentSession is the conversation an agent had open. New means it hadn't
// started one yet, so there is nothing to resume.
type AgentSession struct {
	Tool  string   `json:"tool"`
	ID    string   `json:"id,omitempty"`
	Name  string   `json:"name,omitempty"`
	New   bool     `json:"new,omitempty"`
	Flags []string `json:"flags,omitempty"`
}

// UnmarshalJSON also reads format 1, which stored Claude Code as kind "claude".
func (p *Program) UnmarshalJSON(data []byte) error {
	type plain Program
	var v struct {
		plain
		Claude *AgentSession `json:"claude"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*p = Program(v.plain)
	if p.Kind == "claude" {
		p.Kind, p.Agent = Agent, cmp.Or(v.Claude, &AgentSession{})
		p.Agent.Tool = "claude"
	}
	return nil
}

func (s Snapshot) Equal(o Snapshot) bool {
	return bytes.Equal(s.fingerprint(), o.fingerprint())
}

func (s Snapshot) fingerprint() []byte {
	s.SavedAt, s.Host = time.Time{}, ""
	b, _ := json.Marshal(s)
	return b
}

func (s Snapshot) Panes() []Pane {
	var panes []Pane
	for _, w := range s.Windows {
		panes = append(panes, w.Panes...)
	}
	return panes
}

// Linked reports whether s has a window linked into other sessions.
func (s Snapshot) Linked() bool {
	return slices.ContainsFunc(s.Windows, func(w Window) bool { return w.Link != "" })
}

// KeepLinks returns s with the links that windows still open had in prev, an
// earlier snapshot of the same running session. A window stays linked when
// the other sessions it was in close, since they may come back.
func (s Snapshot) KeepLinks(prev Snapshot) Snapshot {
	if s.Instance == "" || s.Instance != prev.Instance {
		return s
	}
	links := map[string]string{}
	for _, w := range prev.Windows {
		if w.ID != "" && w.Link != "" {
			links[w.ID] = w.Link
		}
	}
	s.Windows = slices.Clone(s.Windows)
	for i, w := range s.Windows {
		s.Windows[i].Link = cmp.Or(w.Link, links[w.ID])
	}
	return s
}

func (s Snapshot) Count(kind Kind) int {
	n := 0
	for _, p := range s.Panes() {
		if p.Program.Kind == kind {
			n++
		}
	}
	return n
}

// Loses reports whether next has fewer panes, or fewer panes running a
// program, than s. Those are the changes a shutdown produces; a program
// changing identity, such as a new agent conversation, is not a loss.
func (s Snapshot) Loses(next Snapshot) bool {
	return len(next.Panes()) < len(s.Panes()) || next.programs() < s.programs()
}

// SameOrigin reports whether a session with the given origin is the one s was
// saved from, or was rebuilt from it, rather than a new one that took its name.
func (s Snapshot) SameOrigin(origin string) bool {
	return s.Origin == "" || s.Origin == origin
}

func (s Snapshot) programs() int {
	return len(s.Panes()) - s.Count(Shell)
}
