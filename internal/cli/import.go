package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/resurrect"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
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
		file = a.resurrectSave()
	}
	snaps, err := readResurrect(file)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no tmux-resurrect save at %s", tildify(file))
	}
	if err != nil {
		return err
	}
	return a.importSnapshots(file, snaps)
}

// offerImport asks to bring in the sessions tmux-resurrect saved that
// tmuxresume doesn't have yet. Without a readable save it says nothing.
func (a *app) offerImport() error {
	file := a.resurrectSave()
	snaps, err := readResurrect(file)
	if err != nil {
		return nil
	}
	var names []string
	for _, s := range snaps {
		if !a.saved(s.Session) {
			names = append(names, s.Session)
		}
	}
	if len(names) == 0 {
		return nil
	}
	prompt := a.style.question(fmt.Sprintf("Import the %s tmux-resurrect saved?", count(len(names), "new session")),
		fmt.Sprintf("%s, from its save on %s.", strings.Join(names, ", "), savedAt(snaps[0].SavedAt)))
	if !a.confirm(prompt) {
		return nil
	}
	return a.importSnapshots(file, snaps)
}

// resurrectSave is tmux-resurrect's latest save, in @resurrect-dir if set.
func (a *app) resurrectSave() string {
	dir := resurrect.Dir()
	if custom, err := a.tmux.Run("show-options", "-gqv", "@resurrect-dir"); err == nil && custom != "" {
		dir = resurrect.ExpandDir(custom)
	}
	return filepath.Join(dir, "last")
}

func readResurrect(file string) ([]snapshot.Snapshot, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	snaps, err := resurrect.Parse(f, agent.Load(), info.ModTime(), host)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tildify(file), err)
	}
	return snaps, nil
}

func (a *app) importSnapshots(file string, snaps []snapshot.Snapshot) error {
	imported := 0
	for _, s := range snaps {
		if a.saved(s.Session) {
			fmt.Fprintf(a.out, "Skipped %s: tmuxresume already has it saved.\n", s.Session)
			continue
		}
		if err := a.store.Save(s, a.cfg.Watch.History); err != nil {
			return err
		}
		fmt.Fprintln(a.out, a.style.done(fmt.Sprintf("Imported %s (%s).", s.Session, count(len(s.Windows), "window"))))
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

var continuumRestore = regexp.MustCompile(`(?m)^[ \t]*set(-option)?\b.*@continuum-restore\s+['"]?on\b`)

// continuumRestores reports whether tmux-continuum is set to restore
// sessions when tmux starts, as tmuxresume's restore on start does.
func (a *app) continuumRestores(conf string) bool {
	if v, err := a.tmux.Run("show-options", "-gqv", "@continuum-restore"); err == nil && v == "on" {
		return true
	}
	return continuumRestore.MatchString(conf)
}

const continuumClash = "Turn off tmux-continuum's @continuum-restore, or both will rebuild your sessions when tmux starts."
