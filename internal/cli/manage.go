package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/config"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

func saveCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:               "save [session...]",
		ValidArgsFunction: a.complete(runningSessions, true),
		Short:             "Save sessions right now",
		Long:              "Save the named sessions, or every tracked session, right now instead of waiting for the watcher.",
		RunE: func(_ *cobra.Command, args []string) error {
			return a.save(args)
		},
	}
}

func (a *app) save(names []string) error {
	captured, err := a.capture()
	if errors.Is(err, tmux.ErrNoServer) {
		return errors.New("tmux is not running")
	}
	if err != nil {
		return err
	}
	saved := map[string]bool{}
	for _, c := range captured {
		s := c.Snapshot
		if len(names) > 0 && !slices.Contains(names, s.Session) || len(names) == 0 && !a.cfg.Tracks(s.Session) {
			continue
		}
		if a.store.Restoring(s.Session) {
			fmt.Fprintf(a.out, "Skipped %s: it is being restored.\n", s.Session)
			continue
		}
		if old, err := a.store.Load(s.Session); len(names) == 0 && err == nil && !old.SameOrigin(s.Origin) && old.Loses(s) {
			fmt.Fprintf(a.out, "Kept the saved %s: the running one is a new, smaller session. Name it to save it anyway.\n", s.Session)
			continue
		}
		if err := a.store.Save(s, a.cfg.Watch.History); err != nil {
			return err
		}
		saved[s.Session] = true
		fmt.Fprintf(a.out, "Saved %s (%d windows, %d panes)\n", s.Session, len(s.Windows), len(s.Panes()))
	}
	for _, n := range names {
		if !saved[n] {
			return fmt.Errorf("no running session named %q", n)
		}
	}
	if len(saved) == 0 {
		fmt.Fprintln(a.out, "No tracked sessions are running.")
	}
	return nil
}

func forgetCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:               "forget <session...>",
		Short:             "Delete saved sessions and their history",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: a.complete(savedSessions, true),
		RunE: func(_ *cobra.Command, args []string) error {
			for _, name := range args {
				if err := a.store.Forget(name); errors.Is(err, store.ErrNotFound) {
					return fmt.Errorf("no saved session named %q", name)
				} else if err != nil {
					return err
				}
				fmt.Fprintf(a.out, "Forgot %s\n", name)
			}
			if a.store.WatcherRunning() {
				fmt.Fprintln(a.out, "A forgotten session that is still running and tracked is saved again by the watcher; untrack it to stop that.")
			}
			return nil
		},
	}
}

func trackCmd(a *app, track bool) *cobra.Command {
	use, short, sessions := "track <session...>", "Record only these sessions (plus any already tracked)", runningSessions
	if !track {
		use, short, sessions = "untrack <session...>", "Stop recording these sessions", anySessions
	}
	return &cobra.Command{
		Use:               use,
		Short:             short,
		ValidArgsFunction: a.complete(sessions, true),
		Args:              cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return a.setTracking(args, track)
		},
	}
}

func (a *app) setTracking(names []string, track bool) error {
	data, err := os.ReadFile(a.cfgPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	trackList, ignore := tracking(a.cfg, names, track)
	if track {
		for _, n := range names {
			for _, pattern := range ignore {
				if config.Match(pattern, n) {
					return fmt.Errorf("%s is ignored by %q under ignore in %s; remove that first", n, pattern, tildify(a.cfgPath))
				}
			}
		}
	}
	content, err := config.SetList(string(data), "track", trackList)
	if err != nil {
		return fmt.Errorf("%s: %w", a.cfgPath, err)
	}
	if !slices.Equal(ignore, a.cfg.Ignore) {
		if content, err = config.SetList(content, "ignore", ignore); err != nil {
			return fmt.Errorf("%s: %w", a.cfgPath, err)
		}
	}
	if err := a.writeConfig(content); err != nil {
		return err
	}
	desc := strings.Join(trackList, ", ")
	if len(trackList) == 0 {
		desc = "nothing"
	}
	if len(ignore) > 0 {
		desc += " (ignoring " + strings.Join(ignore, ", ") + ")"
	}
	fmt.Fprintf(a.out, "Tracking %s\nUpdated %s\n", desc, tildify(a.cfgPath))
	return nil
}

// tracking works out the new track and ignore lists. Tracking sessions that
// were only ignored just stops ignoring them, so it undoes an untrack.
// Otherwise the first explicit track replaces the default "track everything".
func tracking(cfg config.Config, names []string, track bool) (trackList, ignore []string) {
	trackList, ignore = slices.Clone(cfg.Track), slices.Clone(cfg.Ignore)
	if !track {
		for _, n := range names {
			trackList = slices.DeleteFunc(trackList, func(s string) bool { return s == n })
			if (config.Config{Track: trackList, Ignore: ignore}).Tracks(n) {
				ignore = append(ignore, n)
			}
		}
		return trackList, ignore
	}
	undo := true
	for _, n := range names {
		undo = undo && slices.Contains(ignore, n)
		ignore = slices.DeleteFunc(ignore, func(s string) bool { return s == n })
	}
	probe := config.Config{Track: trackList, Ignore: ignore}
	if undo && !slices.ContainsFunc(names, func(n string) bool { return !probe.Tracks(n) }) {
		return trackList, ignore
	}
	if slices.Equal(trackList, config.Default().Track) {
		trackList = nil
	}
	for _, n := range names {
		if !slices.Contains(trackList, n) {
			trackList = append(trackList, n)
		}
	}
	return trackList, ignore
}

func (a *app) writeConfig(content string) error {
	if err := os.MkdirAll(filepath.Dir(a.cfgPath), 0o755); err != nil {
		return err
	}
	return writeFile(a.cfgPath, []byte(content))
}

// writeFile replaces a user's file all at once, so a crash can't leave it
// half written. A symlinked file, as in a dotfiles repo, stays a symlink.
func writeFile(path string, data []byte) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), mode)
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
