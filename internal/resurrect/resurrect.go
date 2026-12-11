// Package resurrect reads tmux-resurrect save files, so people moving over
// keep the sessions they saved with it.
package resurrect

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

// Dir is where tmux-resurrect keeps its saves when @resurrect-dir is unset.
func Dir() string {
	home, _ := os.UserHomeDir()
	if dir := filepath.Join(home, ".tmux", "resurrect"); exists(dir) {
		return dir
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "tmux", "resurrect")
}

// ExpandDir expands a @resurrect-dir value the way tmux-resurrect does.
func ExpandDir(dir string) string {
	home, _ := os.UserHomeDir()
	return strings.NewReplacer("$HOME", home, "~", home).Replace(dir)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Parse turns a save file into one snapshot per session, in the order the
// sessions appear. Agents recognise the coding agents among pane commands.
func Parse(r io.Reader, agents []agent.Agent, savedAt time.Time, host string) ([]snapshot.Snapshot, error) {
	var snaps []snapshot.Snapshot
	session := func(name string) *snapshot.Snapshot {
		i := slices.IndexFunc(snaps, func(s snapshot.Snapshot) bool { return s.Session == name })
		if i < 0 {
			snaps = append(snaps, snapshot.Snapshot{Version: snapshot.Version, Session: name, Host: host, SavedAt: savedAt})
			i = len(snaps) - 1
		}
		return &snaps[i]
	}
	window := func(s *snapshot.Snapshot, index int) *snapshot.Window {
		i := slices.IndexFunc(s.Windows, func(w snapshot.Window) bool { return w.Index == index })
		if i < 0 {
			s.Windows = append(s.Windows, snapshot.Window{Index: index, AutoRename: true})
			i = len(s.Windows) - 1
		}
		return &s.Windows[i]
	}

	lines := bufio.NewScanner(r)
	lines.Buffer(nil, 1<<20)
	for n := 1; lines.Scan(); n++ {
		f := strings.Split(lines.Text(), "\t")
		switch f[0] {
		case "pane":
			if len(f) != 11 {
				return nil, fmt.Errorf("line %d: a pane line with %d fields", n, len(f))
			}
			flags, paneIndex, title := f[4], f[5], f[6]
			if !strings.HasPrefix(flags, ":") {
				flags, paneIndex, title = f[5], f[6], ""
			}
			index, err1 := strconv.Atoi(f[2])
			pane, err2 := strconv.Atoi(paneIndex)
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("line %d: bad window or pane index", n)
			}
			w := window(session(f[1]), index)
			w.Zoomed = w.Zoomed || strings.Contains(flags, "Z") && f[8] == "1"
			cwd := strings.ReplaceAll(strings.TrimPrefix(f[7], ":"), `\ `, " ")
			w.Panes = append(w.Panes, snapshot.Pane{
				Index:   pane,
				Cwd:     cwd,
				Active:  f[8] == "1",
				Program: program(strings.TrimPrefix(f[10], ":"), f[9], title, cwd, agents),
			})
		case "window":
			if len(f) < 7 {
				return nil, fmt.Errorf("line %d: a window line with %d fields", n, len(f))
			}
			index, err := strconv.Atoi(f[2])
			if err != nil {
				return nil, fmt.Errorf("line %d: bad window index", n)
			}
			w := window(session(f[1]), index)
			w.Name = strings.TrimPrefix(f[3], ":")
			w.Active = f[4] == "1"
			w.Layout = f[6]
			w.AutoRename = len(f) < 8 || f[7] != "off"
		}
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	for i := range snaps {
		for _, w := range snaps[i].Windows {
			slices.SortFunc(w.Panes, func(a, b snapshot.Pane) int { return a.Index - b.Index })
		}
		slices.SortFunc(snaps[i].Windows, func(a, b snapshot.Window) int { return a.Index - b.Index })
	}
	return snaps, nil
}

// program works out what ran in a pane. tmux-resurrect saves the command line
// of the pane's child process, which is empty when the pane runs a program
// directly, so the pane's current command fills in.
func program(command, current, title, cwd string, agents []agent.Agent) snapshot.Program {
	args := strings.Fields(command)
	if len(args) == 0 && current != "" && !shell.IsShell(current) {
		args = []string{current}
	}
	if len(args) == 0 {
		return snapshot.Program{Kind: snapshot.Shell}
	}
	pane := agent.Pane{Procs: []agent.Process{{Args: args}}, Cwd: cwd, Title: title}
	for _, a := range agents {
		if !a.Runs(pane.Procs[0].Args) {
			continue
		}
		if s, _, ok := a.Find(pane); ok {
			return snapshot.Program{Kind: snapshot.Agent, Agent: &s}
		}
	}
	return snapshot.Program{Kind: snapshot.Command, Command: args}
}
