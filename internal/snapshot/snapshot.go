package snapshot

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

const Version = 1

type Snapshot struct {
	Version int       `json:"version"`
	Session string    `json:"session"`
	Host    string    `json:"host,omitempty"`
	SavedAt time.Time `json:"saved_at"`
	Windows []Window  `json:"windows"`
}

type Window struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	AutoRename bool   `json:"auto_rename,omitempty"`
	Layout     string `json:"layout"`
	Active     bool   `json:"active,omitempty"`
	Zoomed     bool   `json:"zoomed,omitempty"`
	Panes      []Pane `json:"panes"`
}

type Pane struct {
	Index   int     `json:"index"`
	Cwd     string  `json:"cwd"`
	Active  bool    `json:"active,omitempty"`
	Program Program `json:"program"`
}

type Kind string

const (
	Shell   Kind = "shell"
	Claude  Kind = "claude"
	Command Kind = "command"
)

type Program struct {
	Kind    Kind           `json:"kind"`
	Command []string       `json:"command,omitempty"`
	Claude  *ClaudeSession `json:"claude,omitempty"`
}

type ClaudeSession struct {
	ID    string   `json:"id,omitempty"`
	Name  string   `json:"name,omitempty"`
	Flags []string `json:"flags,omitempty"`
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

func (s Snapshot) Count(kind Kind) int {
	n := 0
	for _, p := range s.Panes() {
		if p.Program.Kind == kind {
			n++
		}
	}
	return n
}

// Assets lists what a restore would bring back; a snapshot that lacks any
// asset of another is a lossy successor of it.
func (s Snapshot) Assets() map[string]int {
	assets := map[string]int{}
	for _, p := range s.Panes() {
		assets["pane"]++
		switch p.Program.Kind {
		case Claude:
			id := ""
			if p.Program.Claude != nil {
				id = p.Program.Claude.ID
			}
			assets["claude:"+id]++
		case Command:
			assets["command:"+strings.Join(p.Program.Command, "\x00")]++
		}
	}
	return assets
}

func (s Snapshot) Loses(next Snapshot) bool {
	have := next.Assets()
	for k, n := range s.Assets() {
		if have[k] < n {
			return true
		}
	}
	return false
}
