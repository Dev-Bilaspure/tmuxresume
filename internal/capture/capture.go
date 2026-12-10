package capture

import (
	"slices"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

type Processes interface {
	Children(pid int) []int
	Descendants(pid int) []int
	Name(pid int) string
	Args(pid int) []string
}

type Capturer struct {
	Procs  Processes
	Agents []agent.Agent
	Host   string
	Now    time.Time
}

type Session struct {
	ID       string
	Snapshot snapshot.Snapshot
}

func (c Capturer) Sessions(panes []tmux.Pane) []Session {
	var sessions []Session
	index := map[string]int{}
	for _, p := range panes {
		i, ok := index[p.SessionID]
		if !ok {
			i = len(sessions)
			index[p.SessionID] = i
			sessions = append(sessions, Session{ID: p.SessionID, Snapshot: snapshot.Snapshot{
				Version: snapshot.Version,
				Session: p.SessionName,
				Origin:  p.Origin,
				Host:    c.Host,
				SavedAt: c.Now,
			}})
		}
		w := window(&sessions[i].Snapshot, p)
		prog, cwd := c.program(p)
		if cwd == "" {
			cwd = p.Path
		}
		w.Panes = append(w.Panes, snapshot.Pane{Index: p.PaneIndex, Cwd: cwd, Active: p.PaneActive, Program: prog})
	}
	for i := range sessions {
		sortSnapshot(&sessions[i].Snapshot)
	}
	return sessions
}

func window(s *snapshot.Snapshot, p tmux.Pane) *snapshot.Window {
	for i := range s.Windows {
		if s.Windows[i].Index == p.WindowIndex {
			return &s.Windows[i]
		}
	}
	s.Windows = append(s.Windows, snapshot.Window{
		Index:      p.WindowIndex,
		Name:       p.WindowName,
		AutoRename: p.AutoRename,
		Layout:     p.Layout,
		Active:     p.WindowActive,
		Zoomed:     p.Zoomed,
	})
	return &s.Windows[len(s.Windows)-1]
}

func sortSnapshot(s *snapshot.Snapshot) {
	slices.SortFunc(s.Windows, func(a, b snapshot.Window) int { return a.Index - b.Index })
	for _, w := range s.Windows {
		slices.SortFunc(w.Panes, func(a, b snapshot.Pane) int { return a.Index - b.Index })
	}
}

func (c Capturer) program(p tmux.Pane) (snapshot.Program, string) {
	pane := agent.Pane{Cwd: p.Path, Title: p.Title}
	for _, pid := range append([]int{p.PID}, c.Procs.Descendants(p.PID)...) {
		pane.Procs = append(pane.Procs, agent.Process{PID: pid, Args: c.Procs.Args(pid)})
	}
	for _, a := range c.Agents {
		if s, cwd, ok := a.Find(pane); ok {
			return snapshot.Program{Kind: snapshot.Agent, Agent: &s}, cwd
		}
	}

	fg := c.foreground(p)
	if fg == 0 {
		return snapshot.Program{Kind: snapshot.Shell}, ""
	}
	args := c.Procs.Args(fg)
	if len(args) == 0 {
		return snapshot.Program{Kind: snapshot.Shell}, ""
	}
	return snapshot.Program{Kind: snapshot.Command, Command: args}, ""
}

func (c Capturer) foreground(p tmux.Pane) int {
	name := c.Procs.Name(p.PID)
	kids := c.Procs.Children(p.PID)
	interactive := !slices.Contains(c.Procs.Args(p.PID), "-c")
	if shell.IsShell(name) && interactive && (len(kids) == 0 || p.Command == name) {
		return 0
	}
	if len(kids) == 0 {
		return p.PID
	}
	for _, k := range kids {
		if c.Procs.Name(k) == p.Command {
			return k
		}
	}
	return kids[len(kids)-1]
}
