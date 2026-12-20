package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/closed"
	"github.com/Dev-Bilaspure/tmuxresume/internal/picker"
	"github.com/Dev-Bilaspure/tmuxresume/internal/restore"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

const maxClosed = 10

func reopenCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "reopen",
		Short: "Bring back a window or pane you closed",
		Long: "Bring back a window or pane closed in a running session, with its layout, its\n" +
			"directories and the programs and conversations that were running in it.",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(*cobra.Command, []string) error {
			items, err := a.closed()
			if err != nil {
				return err
			}
			if len(items) == 0 {
				fmt.Fprintln(a.out, "Nothing closed to reopen.")
				return nil
			}
			if !a.interactive {
				fmt.Fprintln(a.out, strings.Join(closedRows(items), "\n"))
				return nil
			}
			i, ok, err := a.choose(picker.Picker{Prompt: "Reopen which?", Rows: closedRows(items)})
			if err != nil || !ok {
				return err
			}
			return a.reopen(items[i])
		},
	}
}

// closed lists the windows and panes closed in running sessions, newest
// first.
func (a *app) closed() ([]closed.Item, error) {
	panes, err := a.tmux.Panes()
	if errors.Is(err, tmux.ErrNoServer) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	open := map[string]bool{}
	instances := map[string]string{}
	var names []string
	for _, p := range panes {
		open[p.WindowID], open[p.PaneID] = true, true
		if _, ok := instances[p.SessionName]; !ok {
			names = append(names, p.SessionName)
		}
		instances[p.SessionName] = p.Server + p.SessionID
	}
	// Window and pane ids are unique to the server, and sessions in a group
	// share their windows, so an id closed or reopened in one is in all.
	listed := map[string]bool{}
	for _, name := range names {
		for id := range a.store.Reopened(instances[name]) {
			listed[id] = true
		}
	}
	var items []closed.Item
	for _, name := range names {
		if !a.cfg.Tracks(name) {
			continue
		}
		for _, it := range closed.Find(name, instances[name], a.snapshots(name), func(id string) bool { return open[id] }) {
			if !listed[it.ID()] {
				listed[it.ID()] = true
				items = append(items, it)
			}
		}
	}
	slices.SortStableFunc(items, func(x, y closed.Item) int { return closedAt(y).Compare(closedAt(x)) })
	return items[:min(len(items), maxClosed)], nil
}

// snapshots returns a session's saved snapshots, newest first.
func (a *app) snapshots(name string) []snapshot.Snapshot {
	var snaps []snapshot.Snapshot
	if s, err := a.store.Load(name); err == nil {
		snaps = append(snaps, s)
	}
	history, _ := a.store.History(name)
	for _, e := range history {
		snaps = append(snaps, e.Snapshot)
	}
	return snaps
}

func closedAt(it closed.Item) time.Time {
	if it.At.IsZero() {
		return time.Now()
	}
	return it.At
}

func (a *app) reopen(it closed.Item) error {
	lock, err := a.lockRestore(it.Session)
	if err != nil {
		return err
	}
	defer lock.Release()
	if !a.stillClosed(it) {
		return fmt.Errorf("%s is open again", what(it))
	}
	o := restore.Options{Runs: a.cfg.Runs, Warnf: a.warnf, Start: a.paneStart(it.Session, it.Instance)}
	var pane string
	if it.Pane < 0 {
		pane, err = restore.ReopenWindow(a.tmux, it.Session, it.Window, o)
	} else {
		pane, err = restore.ReopenPane(a.tmux, a.withReopened(it), it.Pane, o)
	}
	if pane != "" {
		as := ""
		if it.Pane >= 0 {
			as = pane
		}
		if err := a.store.MarkReopened(it.Instance, it.ID(), as); err != nil {
			a.warnf("could not record that %s was reopened: %v", what(it), err)
		}
	}
	if err != nil {
		return err
	}
	return a.focus(pane, what(it))
}

// withReopened returns the window a closed pane was in, with its neighbours
// that were reopened since under the ids they came back as.
func (a *app) withReopened(it closed.Item) snapshot.Window {
	w := it.Window
	w.Panes = slices.Clone(w.Panes)
	moved := a.store.Reopened(it.Instance)
	for j := range w.Panes {
		if id := moved[w.Panes[j].ID]; id != "" && j != it.Pane {
			w.Panes[j].ID = id
		}
	}
	return w
}

func (a *app) stillClosed(it closed.Item) bool {
	items, err := a.closed()
	return err == nil && slices.ContainsFunc(items, func(c closed.Item) bool {
		return c.Instance == it.Instance && c.ID() == it.ID()
	})
}

func (a *app) focus(pane, what string) error {
	session, err := a.tmux.Run("display-message", "-p", "-t", pane, "#{session_name}")
	if err != nil {
		return err
	}
	if _, err := a.tmux.Run("select-window", "-t", pane); err != nil {
		return err
	}
	if _, err := a.tmux.Run("select-pane", "-t", pane); err != nil {
		return err
	}
	if os.Getenv("TMUX") != "" {
		_, err := a.tmux.Run("switch-client", "-t", "="+session)
		return err
	}
	fmt.Fprintf(a.out, "Reopened %s in %s.\n", what, session)
	return nil
}

func closedRows(items []closed.Item) []string {
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, it := range items {
		panes := it.Window.Panes
		if it.Pane >= 0 {
			panes = panes[it.Pane : it.Pane+1]
		}
		when := "just now"
		if !it.At.IsZero() {
			when = ago(time.Since(it.At))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.Session, what(it), contents(panes), when)
	}
	_ = tw.Flush()
	rows := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	for i, r := range rows {
		rows[i] = strings.TrimRight(r, " ")
	}
	return rows
}

func what(it closed.Item) string {
	if it.Pane < 0 {
		return "window " + it.Window.Name
	}
	return "pane in " + it.Window.Name
}

func contents(panes []snapshot.Pane) string {
	if len(panes) == 1 {
		return paneSummary(panes[0])
	}
	s := count(len(panes), "pane")
	agents := 0
	for _, p := range panes {
		if p.Program.Kind == snapshot.Agent {
			agents++
		}
	}
	if agents > 0 {
		s += ", " + count(agents, "agent")
	}
	return s
}

func paneSummary(p snapshot.Pane) string {
	switch p.Program.Kind {
	case snapshot.Agent:
		s := kind(p.Program)
		if p.Program.Agent != nil && p.Program.Agent.Name != "" {
			s += ": " + p.Program.Agent.Name
		}
		return shorten(s, 40)
	case snapshot.Command:
		return shorten(shell.Join(p.Program.Command), 40)
	}
	return shorten(tildify(p.Cwd), 40)
}

func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
