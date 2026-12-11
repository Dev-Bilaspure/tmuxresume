package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/resurrect"
)

func importCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "import [file]",
		Short: "Import the sessions tmux-resurrect saved",
		Long: "Import the sessions in a tmux-resurrect save, by default the latest one.\n" +
			"Sessions tmuxresume has saved itself are left alone.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			file := ""
			if len(args) > 0 {
				file = args[0]
			}
			return a.importResurrect(file)
		},
	}
}

func (a *app) importResurrect(file string) error {
	if file == "" {
		dir := resurrect.Dir()
		if custom, err := a.tmux.Run("show-options", "-gqv", "@resurrect-dir"); err == nil && custom != "" {
			dir = resurrect.ExpandDir(custom)
		}
		file = filepath.Join(dir, "last")
	}
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no tmux-resurrect save at %s", tildify(file))
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	snaps, err := resurrect.Parse(f, agent.Load(), info.ModTime(), host)
	if err != nil {
		return fmt.Errorf("%s: %w", tildify(file), err)
	}

	imported := 0
	for _, s := range snaps {
		if a.saved(s.Session) {
			fmt.Fprintf(a.out, "Skipped %s: tmuxresume already has it saved.\n", s.Session)
			continue
		}
		if err := a.store.Save(s, a.cfg.Watch.History); err != nil {
			return err
		}
		fmt.Fprintf(a.out, "Imported %s (%s).\n", s.Session, count(len(s.Windows), "window"))
		imported++
	}
	switch {
	case len(snaps) == 0:
		fmt.Fprintf(a.out, "%s has no sessions.\n", tildify(file))
	case imported > 0:
		fmt.Fprintln(a.out, "Bring them back with `tmuxresume resume <name>`, or pick one with `tmuxresume`.")
	}
	return nil
}
