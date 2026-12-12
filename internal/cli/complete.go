package cli

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

// A suggestion is a word to offer on Tab, and what it is.
type suggestion struct {
	name, about string
}

// complete offers the suggestions source gives for a command's arguments,
// leaving out ones already typed. Without many, it offers them only for the
// first argument.
func (a *app) complete(source func(a *app) []suggestion, many bool) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if !many && len(args) > 0 || a.prepare(cmd) != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var out []cobra.Completion
		for _, s := range source(a) {
			if !slices.Contains(args, s.name) {
				out = append(out, cobra.CompletionWithDesc(s.name, s.about))
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

// prepare sets the app up for the tmux server named on the command line. The
// usual setup runs before completion has read -L and -S. A hung server gives
// up quickly, since someone is waiting on Tab.
func (a *app) prepare(cmd *cobra.Command) error {
	err := a.setup(cmd.Flag("socket-name").Value.String(), cmd.Flag("socket-path").Value.String())
	a.tmux.Timeout = 2 * time.Second
	return err
}

func savedSessions(a *app) []suggestion {
	return saved(a, a.running())
}

func runningSessions(a *app) []suggestion {
	sessions, _ := a.tmux.Sessions()
	return live(a, sessions)
}

func anySessions(a *app) []suggestion {
	sessions, _ := a.tmux.Sessions()
	out := live(a, sessions)
	for _, s := range saved(a, byName(sessions)) {
		if !slices.ContainsFunc(out, func(o suggestion) bool { return o.name == s.name }) {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(x, y suggestion) int { return strings.Compare(x.name, y.name) })
	return out
}

func saved(a *app, running map[string]tmux.Session) []suggestion {
	snaps, _ := a.store.List()
	var out []suggestion
	for _, s := range snaps {
		about := contentsOf(s, false) + ", saved " + ago(time.Since(s.SavedAt))
		if st := status(s, running); st != "saved" {
			about += ", " + st
		}
		out = append(out, suggestion{s.Session, about})
	}
	return out
}

func live(a *app, sessions []tmux.Session) []suggestion {
	var out []suggestion
	for _, s := range sessions {
		about := count(s.Windows, "window") + ", running"
		if !a.cfg.Tracks(s.Name) {
			about += ", not tracked"
		}
		out = append(out, suggestion{s.Name, about})
	}
	return out
}

// completeSnapshots offers the older snapshots of the session named before
// --snapshot, newest first, each with the time it was saved.
func (a *app) completeSnapshots(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) == 0 || a.prepare(cmd) != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	entries, _ := a.store.History(args[0])
	var out []cobra.Completion
	for _, e := range entries {
		about := stamp(e.Snapshot.SavedAt, time.Now()) + ", " + contentsOf(e.Snapshot, true)
		out = append(out, cobra.CompletionWithDesc(e.ID, about))
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
}

// completeSockets offers the tmux servers running as this user, as tmux -L
// names them.
func completeSockets(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	dir := filepath.Join(cmp.Or(os.Getenv("TMUX_TMPDIR"), "/tmp"), "tmux-"+strconv.Itoa(os.Getuid()))
	files, _ := os.ReadDir(dir)
	var out []cobra.Completion
	for _, f := range files {
		if f.Type()&os.ModeSocket != 0 {
			out = append(out, cobra.CompletionWithDesc(f.Name(), "tmux server"))
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// contentsOf sums up a snapshot: its windows, its panes if asked, and its
// agents.
func contentsOf(s snapshot.Snapshot, panes bool) string {
	about := count(len(s.Windows), "window")
	if panes {
		about += ", " + count(len(s.Panes()), "pane")
	}
	if n := s.Count(snapshot.Agent); n > 0 {
		about += ", " + count(n, "agent")
	}
	return about
}
