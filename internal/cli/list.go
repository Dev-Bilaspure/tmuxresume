package cli

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

func lsCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:               "ls",
		Aliases:           []string{"list"},
		Short:             "List saved sessions",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE:              func(*cobra.Command, []string) error { return a.list() },
	}
}

func (a *app) list() error {
	snaps, err := a.store.List()
	if err != nil {
		return err
	}
	if len(snaps) == 0 {
		fmt.Fprintln(a.out, "No saved sessions yet.")
		if !a.store.WatcherRunning() {
			fmt.Fprintln(a.out, "Run `tmuxresume init` to start recording.")
		}
		return nil
	}
	running := a.running()
	tw := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tWINDOWS\tPANES\tAGENTS\tSAVED\tSTATUS")
	for _, s := range snaps {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%s\t%s\n",
			s.Session, len(s.Windows), len(s.Panes()), s.Count(snapshot.Agent), ago(time.Since(s.SavedAt)), status(s, running))
	}
	return tw.Flush()
}

func status(s snapshot.Snapshot, running map[string]tmux.Session) string {
	live, ok := running[s.Session]
	switch {
	case !ok:
		return "saved"
	case !s.SameOrigin(live.Origin):
		return "saved (name in use)"
	}
	return "running"
}

func showCmd(a *app) *cobra.Command {
	var id string
	cmd := &cobra.Command{
		Use:               "show <session>",
		Short:             "Show what a saved session contains",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.complete(savedSessions, false),
		RunE: func(_ *cobra.Command, args []string) error {
			snap, err := a.load(args[0], id)
			if err != nil {
				return err
			}
			return printSnapshot(a.out, snap)
		},
	}
	cmd.Flags().StringVar(&id, "snapshot", "", "show an older snapshot (see tmuxresume history)")
	_ = cmd.RegisterFlagCompletionFunc("snapshot", a.completeSnapshots)
	return cmd
}

func printSnapshot(w io.Writer, s snapshot.Snapshot) error {
	width := 0
	for _, p := range s.Panes() {
		width = max(width, utf8.RuneCountInString(tildify(p.Cwd)))
	}
	fmt.Fprintf(w, "%s, saved %s\n", s.Session, ago(time.Since(s.SavedAt)))
	for _, win := range s.Windows {
		mark := " "
		if win.Active {
			mark = "*"
		}
		fmt.Fprintf(w, "%s %d: %s\n", mark, win.Index, win.Name)
		for _, p := range win.Panes {
			line := fmt.Sprintf("    %-*s  %s", width, tildify(p.Cwd), kind(p.Program))
			if d := describe(p.Program); d != "" {
				line += "  " + d
			}
			if _, err := fmt.Fprintln(w, line); err != nil {
				return err
			}
		}
	}
	return nil
}

func kind(p snapshot.Program) string {
	if p.Kind == snapshot.Agent && p.Agent != nil {
		return p.Agent.Tool
	}
	return string(p.Kind)
}

func describe(p snapshot.Program) string {
	switch p.Kind {
	case snapshot.Agent:
		switch {
		case p.Agent == nil:
			return ""
		case p.Agent.New:
			return "(new conversation)"
		case p.Agent.ID == "":
			return "(unknown session)"
		}
		id := p.Agent.ID[strings.LastIndexByte(p.Agent.ID, '-')+1:]
		parts := []string{cmp.Or(p.Agent.Name, id)}
		if p.Agent.Name != "" {
			parts = append(parts, "("+id+")")
		}
		if len(p.Agent.Flags) > 0 {
			parts = append(parts, shell.Join(p.Agent.Flags))
		}
		return strings.Join(parts, " ")
	case snapshot.Command:
		return shell.Join(p.Command)
	}
	return ""
}

func historyCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:               "history <session>",
		Short:             "List older snapshots of a session",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.complete(savedSessions, false),
		RunE: func(_ *cobra.Command, args []string) error {
			entries, err := a.store.History(args[0])
			if err != nil {
				return err
			}
			if len(entries) == 0 {
				fmt.Fprintf(a.out, "No older snapshots of %s.\n", args[0])
				return nil
			}
			tw := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "SNAPSHOT\tSAVED\tWINDOWS\tPANES\tAGENTS")
			for _, e := range entries {
				s := e.Snapshot
				fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%d\n", e.ID, ago(time.Since(s.SavedAt)), len(s.Windows), len(s.Panes()), s.Count(snapshot.Agent))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "\nRestore one with: tmuxresume resume %s --snapshot <SNAPSHOT>\n", shell.Quote(args[0]))
			return nil
		},
	}
}
