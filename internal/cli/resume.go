package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/claude"
	"github.com/Dev-Bilaspure/tmuxresume/internal/restore"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
)

type resumeOptions struct {
	all      bool
	detached bool
	create   bool
	dryRun   bool
	orRun    string
	as       string
	snapshot string
}

func resumeCmd(a *app) *cobra.Command {
	var o resumeOptions
	cmd := &cobra.Command{
		Use:     "resume [session]",
		Aliases: []string{"r", "restore"},
		Short:   "Rebuild a saved session and attach to it",
		Long: "Rebuild a saved session and attach to it. If the session is already running,\n" +
			"resume just attaches. Without a session name it asks which one to bring back.",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: a.completeSaved,
		RunE: func(_ *cobra.Command, args []string) error {
			switch {
			case o.all:
				return a.resumeAll(o)
			case len(args) == 0:
				return a.pick()
			}
			return a.resume(args[0], o)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&o.all, "all", false, "rebuild every saved session that isn't running, without attaching")
	f.BoolVarP(&o.detached, "detached", "d", false, "rebuild without attaching")
	f.BoolVar(&o.create, "create", false, "start an empty session if nothing is saved under that name")
	f.StringVar(&o.orRun, "or-run", "", "run this shell command if nothing is saved under that name")
	f.StringVar(&o.as, "as", "", "rebuild under a different session name")
	f.StringVar(&o.snapshot, "snapshot", "", "rebuild from an older snapshot (see tmuxresume history)")
	f.BoolVar(&o.dryRun, "dry-run", false, "print the tmux commands instead of running them")
	cmd.MarkFlagsMutuallyExclusive("create", "or-run")
	return cmd
}

func (a *app) resume(name string, o resumeOptions) error {
	target := cmp.Or(o.as, name)
	if o.dryRun {
		return a.rebuild(name, target, o)
	}
	if !a.tmux.HasSession(target) {
		lock, err := a.lockRestore(target)
		if err != nil {
			return err
		}
		err = a.rebuild(name, target, o)
		lock.Release()
		if err != nil {
			return err
		}
	}
	return a.attach(target, o.detached)
}

// lockRestore makes concurrent resumes of one session, such as two terminals
// opening at login, take turns: the second waits and then finds the session
// running.
func (a *app) lockRestore(target string) (*store.Lock, error) {
	lock, err := a.store.LockRestore(target, time.Second)
	if errors.Is(err, store.ErrLocked) {
		fmt.Fprintf(a.errOut, "Waiting for another tmuxresume to finish restoring %s...\n", target)
		lock, err = a.store.LockRestore(target, time.Minute)
	}
	if errors.Is(err, store.ErrLocked) {
		return nil, fmt.Errorf("%s is still being restored by another tmuxresume", target)
	}
	return lock, err
}

func (a *app) rebuild(name, target string, o resumeOptions) error {
	if !o.dryRun && a.tmux.HasSession(target) {
		return nil
	}
	var runner restore.Runner = a.tmux
	if o.dryRun {
		runner = &restore.DryRun{Out: a.out}
	}
	if o.snapshot == "" && !a.saved(name) {
		switch {
		case o.orRun != "" && o.dryRun:
			fmt.Fprintln(a.out, "sh -c", shell.Quote(o.orRun))
			return nil
		case o.orRun != "":
			return execShell(o.orRun)
		case o.create:
			if _, err := runner.Run("new-session", "-d", "-s", target); err != nil || o.dryRun {
				return err
			}
			a.startWatcher()
			return nil
		}
	}
	snap, err := a.load(name, o.snapshot)
	if err != nil {
		return err
	}
	err = restore.Restore(runner, snap, restore.Options{
		Name:      target,
		Runs:      a.cfg.Runs,
		ClaudeHas: func(id string) bool { return claude.TranscriptExists(claude.ConfigDir(), id) },
		Warnf:     a.warnf,
	})
	if err != nil || o.dryRun {
		return err
	}
	a.startWatcher()
	return nil
}

func (a *app) saved(name string) bool {
	_, err := a.store.Load(name)
	return err == nil
}

func (a *app) startWatcher() {
	if err := a.ensureWatcher(); err != nil {
		a.warnf("could not start the watcher: %v", err)
	}
}

func (a *app) resumeAll(o resumeOptions) error {
	snaps, err := a.store.List()
	if err != nil {
		return err
	}
	running := a.running()
	var errs []error
	restored := 0
	for _, s := range snaps {
		if running[s.Session] || !a.cfg.Tracks(s.Session) {
			continue
		}
		if err := a.resume(s.Session, resumeOptions{detached: true, dryRun: o.dryRun}); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Session, err))
			continue
		}
		restored++
	}
	if restored == 0 && len(errs) == 0 {
		fmt.Fprintln(a.out, "Nothing to resume: every saved session is already running.")
	}
	return errors.Join(errs...)
}

func (a *app) attach(name string, detached bool) error {
	if detached || !a.interactive {
		fmt.Fprintf(a.out, "%s is ready. Attach with: tmux attach -t %s\n", name, name)
		return nil
	}
	if os.Getenv("TMUX") != "" {
		_, err := a.tmux.Run("switch-client", "-t", "="+name)
		return err
	}
	bin, err := exec.LookPath(a.tmux.Path())
	if err != nil {
		return err
	}
	return syscall.Exec(bin, append([]string{"tmux"}, a.tmux.Args("attach-session", "-t", "="+name)...), os.Environ())
}

func execShell(command string) error {
	sh, err := exec.LookPath("sh")
	if err != nil {
		return err
	}
	return syscall.Exec(sh, []string{"sh", "-c", command}, os.Environ())
}

func (a *app) pick() error {
	snaps, err := a.store.List()
	if err != nil {
		return err
	}
	if len(snaps) == 0 {
		return a.list()
	}
	running := a.running()
	for i, s := range snaps {
		status := ""
		if running[s.Session] {
			status = "  (running)"
		}
		fmt.Fprintf(a.out, "%2d) %s%s\n", i+1, s.Session, status)
	}
	i, ok := a.choose("Resume which session?", len(snaps))
	if !ok {
		return nil
	}
	return a.resume(snaps[i].Session, resumeOptions{})
}
