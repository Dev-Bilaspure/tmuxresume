package capture

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

type Processes interface {
	Children(pid int) []int
	Name(pid int) string
	Args(pid int) []string
	Getenv(pid int, key string) (string, bool)
}

type Capturer struct {
	Procs  Processes
	Agents []agent.Agent
	Host   string
	Now    time.Time
	// Path is the PATH a new tmux pane starts with, which is what a
	// rebuilt pane's shell will search.
	Path string
	// Self is the tmuxresume executable, which rebuilt panes start through.
	Self string
}

type Session struct {
	ID       string
	Snapshot snapshot.Snapshot
	Panes    []tmux.Pane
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
				Version:  snapshot.Version,
				Session:  p.SessionName,
				Origin:   p.Origin,
				Instance: p.Server + p.SessionID,
				Group:    p.Group,
				Host:     c.Host,
				SavedAt:  c.Now,
			}})
		}
		sessions[i].Panes = append(sessions[i].Panes, p)
		w := window(&sessions[i].Snapshot, p)
		prog, cwd := c.program(p)
		if cwd == "" {
			cwd = p.Path
		}
		w.Panes = append(w.Panes, snapshot.Pane{ID: p.PaneID, Index: p.PaneIndex, Cwd: cwd, Active: p.PaneActive, Program: prog})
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
	w := snapshot.Window{
		ID:         p.WindowID,
		Index:      p.WindowIndex,
		Name:       p.WindowName,
		AutoRename: p.AutoRename,
		Layout:     p.Layout,
		Active:     p.WindowActive,
		Zoomed:     p.Zoomed,
	}
	if p.Linked {
		w.Link = p.Link
	}
	s.Windows = append(s.Windows, w)
	return &s.Windows[len(s.Windows)-1]
}

func sortSnapshot(s *snapshot.Snapshot) {
	slices.SortFunc(s.Windows, func(a, b snapshot.Window) int { return a.Index - b.Index })
	for _, w := range s.Windows {
		slices.SortFunc(w.Panes, func(a, b snapshot.Pane) int { return a.Index - b.Index })
	}
}

func (c Capturer) program(p tmux.Pane) (snapshot.Program, string) {
	if c.starting(p) {
		return snapshot.Program{Kind: snapshot.Shell}, ""
	}
	procs := c.processes(p.PID)
	for i, proc := range procs {
		for _, a := range c.Agents {
			if !a.Runs(proc.Args) {
				continue
			}
			if s, cwd, ok := a.Find(agent.Pane{Procs: procs[i:], Cwd: p.Path, Title: p.Title}); ok {
				return snapshot.Program{Kind: snapshot.Agent, Agent: &s}, cwd
			}
		}
	}

	fg, typed := c.foreground(p)
	if c.interactiveShell(fg) {
		if fg == p.PID || !c.interactiveShell(p.PID) {
			return snapshot.Program{Kind: snapshot.Shell}, ""
		}
		fg = typed
	}
	args := c.Procs.Args(fg)
	if len(args) == 0 {
		return snapshot.Program{Kind: snapshot.Shell}, ""
	}
	return snapshot.Program{Kind: snapshot.Command, Command: c.asTyped(c.sameServer(fg, p, args), p.Path)}, ""
}

// sameServer names the server a tmux client was talking to on its command
// line, when the client found it through $TMUX or by default: typed into a
// rebuilt pane, whose $TMUX is that pane's own server, it would reach that
// one instead.
func (c Capturer) sameServer(pid int, p tmux.Pane, args []string) []string {
	if filepath.Base(args[0]) != "tmux" || namesServer(args[1:]) {
		return args
	}
	env, ok := c.Procs.Getenv(pid, "TMUX")
	if !ok {
		return args
	}
	path, rest, _ := strings.Cut(env, ",")
	server, _, _ := strings.Cut(rest, ",")
	_, own, _ := strings.Cut(p.Server, "-")
	switch {
	case path == "":
		return slices.Concat(args[:1], []string{"-L", "default"}, args[1:])
	case server != own:
		return slices.Concat(args[:1], []string{"-S", path}, args[1:])
	}
	return args
}

// namesServer reports whether tmux's arguments choose its server with -L or
// -S, which come before the command, alone or with other flags.
func namesServer(args []string) bool {
	for i := 0; i < len(args); i++ {
		flags, ok := strings.CutPrefix(args[i], "-")
		if !ok || flags == "" || flags == "-" {
			return false
		}
		for j, f := range flags {
			if f == 'L' || f == 'S' {
				return true
			}
			if strings.ContainsRune("cfT", f) {
				if j == len(flags)-1 {
					i++
				}
				break
			}
		}
	}
	return false
}

// processes lists a pane's process and those under it, nearest first. It
// doesn't look inside a tmux server, as `tmux -D` runs in the foreground: the
// programs in its panes are for that server to save.
func (c Capturer) processes(pid int) []agent.Process {
	var procs []agent.Process
	seen := map[int]bool{}
	for queue := []int{pid}; len(queue) > 0; queue = queue[1:] {
		pid := queue[0]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		procs = append(procs, agent.Process{PID: pid, Args: c.Procs.Args(pid)})
		if !c.tmux(pid) {
			queue = append(queue, c.Procs.Children(pid)...)
		}
	}
	return procs
}

// tmux reports whether pid is tmux, which on Linux names itself after
// what it does, as in "tmux: server".
func (c Capturer) tmux(pid int) bool {
	name := c.Procs.Name(pid)
	return name == "tmux" || strings.HasPrefix(name, "tmux:")
}

var interpreter = regexp.MustCompile(`^(node|nodejs|bun|python[0-9.]*|ruby|perl|php|sh|bash|zsh|dash|ksh)$`)

// asTyped returns a command the way it was most likely typed. A script run
// by its interpreter, such as `node /…/bin/pnpm dev`, becomes `pnpm dev` when
// a new pane would find that very file by name and run it with the same
// interpreter. It then reads as typed, and keeps working after a version
// manager moves to a new interpreter. A script found only through a PATH set
// up later, as by a virtualenv, keeps its full command.
func (c Capturer) asTyped(args []string, cwd string) []string {
	if len(args) < 2 || !interpreter.MatchString(filepath.Base(args[0])) {
		return args
	}
	script, name := args[1], filepath.Base(args[1])
	if !filepath.IsAbs(script) {
		if cwd == "" {
			return args
		}
		script = filepath.Join(cwd, script)
	}
	found := lookPath(name, c.Path, cwd)
	if found == "" || !sameFile(found, script) || shebang(script) != filepath.Base(args[0]) {
		return args
	}
	return append([]string{name}, args[2:]...)
}

// lookPath finds name the way a shell would, including relative PATH
// entries, which are taken from dir.
func lookPath(name, path, dir string) string {
	for _, entry := range filepath.SplitList(path) {
		if !filepath.IsAbs(entry) {
			if dir == "" {
				return ""
			}
			entry = filepath.Join(dir, entry)
		}
		file := filepath.Join(entry, name)
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return file
		}
	}
	return ""
}

// shebang returns the name of the interpreter a script asks for on its
// first line, as in #!/usr/bin/env node or #!/bin/bash.
func shebang(script string) string {
	f, err := os.Open(script)
	if err != nil {
		return ""
	}
	defer f.Close()
	line, _ := bufio.NewReader(io.LimitReader(f, 256)).ReadString('\n')
	words := strings.Fields(strings.TrimPrefix(line, "#!"))
	if !strings.HasPrefix(line, "#!") || len(words) == 0 {
		return ""
	}
	if filepath.Base(words[0]) == "env" {
		for _, w := range words[1:] {
			if !strings.HasPrefix(w, "-") && !strings.Contains(w, "=") {
				return filepath.Base(w)
			}
		}
		return ""
	}
	return filepath.Base(words[0])
}

func sameFile(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

// foreground finds the program tmux shows as running in the pane: the
// process nearest the pane's own that has its name. It also returns the
// pane process's child that led there, which is what was typed at the
// prompt when the program is a nested shell, such as `nix develop`.
func (c Capturer) foreground(p tmux.Pane) (fg, typed int) {
	kids := c.Procs.Children(p.PID)
	if len(kids) == 0 || sameProgram(c.Procs.Name(p.PID), p.Command) && !c.wrapper(p.PID) {
		return p.PID, p.PID
	}
	type step struct{ pid, typed int }
	var queue []step
	for _, k := range kids {
		queue = append(queue, step{k, k})
	}
	seen := map[int]bool{p.PID: true}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		if seen[s.pid] {
			continue
		}
		seen[s.pid] = true
		if sameProgram(c.Procs.Name(s.pid), p.Command) {
			return s.pid, s.typed
		}
		for _, k := range c.Procs.Children(s.pid) {
			queue = append(queue, step{k, s.typed})
		}
	}
	last := kids[len(kids)-1]
	return last, last
}

// sameProgram reports whether a process name and tmux's name for a pane's
// program are the same. Either may be cut short: Linux keeps 15 characters of
// a process name, and tmux on macOS 16.
func sameProgram(name, command string) bool {
	short, long := name, command
	if len(short) > len(long) {
		short, long = long, short
	}
	return short == long || len(short) >= 15 && strings.HasPrefix(long, short)
}

func (c Capturer) interactiveShell(pid int) bool {
	args := c.Procs.Args(pid)
	return (shell.IsShell(c.Procs.Name(pid)) || loginShell(args)) && !shell.RunsScript(args)
}

// starting reports whether a pane's process is still the copy of the tmux
// server that is about to become its shell or command, or tmuxresume's
// start-pane, which becomes a rebuilt pane's shell.
func (c Capturer) starting(p tmux.Pane) bool {
	if args := c.Procs.Args(p.PID); c.Self != "" && len(args) > 1 && args[0] == c.Self && args[1] == "start-pane" {
		return true
	}
	_, pid, ok := strings.Cut(p.Server, "-")
	server, err := strconv.Atoi(pid)
	if !ok || err != nil || server == p.PID || len(c.Procs.Children(p.PID)) > 0 {
		return false
	}
	return slices.Equal(c.Procs.Args(p.PID), c.Procs.Args(server))
}

// loginShell spots a shell started as a login shell, whose first argument
// begins with a dash, even while its name still reads as the tmux process
// that is starting it.
func loginShell(args []string) bool {
	return len(args) > 0 && strings.HasPrefix(args[0], "-") && shell.IsShell(filepath.Base(args[0][1:]))
}

// wrapper reports whether pid is a shell running a command, as tmux starts
// a pane's command with `sh -c`.
func (c Capturer) wrapper(pid int) bool {
	return shell.IsShell(c.Procs.Name(pid)) && slices.Contains(c.Procs.Args(pid), "-c")
}
