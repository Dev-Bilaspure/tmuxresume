package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/picker"
	"github.com/Dev-Bilaspure/tmuxresume/internal/restore"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

type resumeOptions struct {
	all      bool
	detached bool
	create   bool
	dryRun   bool
	as       string
	snapshot string
	pace     time.Duration
	// onStart is set when tmux has just started, when a session the user
	// has started working in must be left alone.
	onStart bool
	// built maps each session group rebuilt so far in this run to a session
	// in it, and links each linked window rebuilt to where it is, since a dry
	// run doesn't create them.
	built map[string]string
	links map[string]string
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
		ValidArgsFunction: a.complete(savedSessions, false),
		RunE: func(_ *cobra.Command, args []string) error {
			switch {
			case o.all && len(args) > 0:
				return errors.New("--all rebuilds every saved session; leave out the name")
			case o.all && (o.as != "" || o.snapshot != "" || o.create):
				return errors.New("--all can't be combined with --as, --snapshot or --create")
			case o.all:
				return a.resumeAll(o)
			case len(args) == 0 && (o.as != "" || o.snapshot != "" || o.create):
				return errors.New("--as, --snapshot and --create need a session name, as in tmuxresume resume web --as web-2")
			case len(args) == 0:
				return a.pick()
			case strings.ContainsAny(o.as, ".:"):
				return fmt.Errorf("tmux session names can't contain . or : (%q)", o.as)
			}
			return a.resume(args[0], o)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&o.all, "all", false, "rebuild every saved session that isn't running, without attaching")
	f.BoolVarP(&o.detached, "detached", "d", false, "rebuild without attaching")
	f.BoolVar(&o.create, "create", false, "start an empty session if nothing is saved under that name")
	f.StringVar(&o.as, "as", "", "rebuild under a different session name")
	f.StringVar(&o.snapshot, "snapshot", "", "rebuild from an older snapshot (see tmuxresume history)")
	f.BoolVar(&o.dryRun, "dry-run", false, "print the tmux commands instead of running them")
	_ = cmd.RegisterFlagCompletionFunc("snapshot", a.completeSnapshots)
	_ = cmd.RegisterFlagCompletionFunc("as", cobra.NoFileCompletions)
	return cmd
}

func (a *app) resume(name string, o resumeOptions) error {
	target := cmp.Or(o.as, name)
	switch {
	case o.dryRun:
		return a.rebuild(name, target, o)
	case !a.tmux.HasSession(target):
		if err := a.lockedRebuild(name, target, o); err != nil {
			return err
		}
	case o.as != "":
		return fmt.Errorf("a session named %s is already running; pick another name for --as", target)
	case o.snapshot != "":
		return fmt.Errorf("%s is running; rebuild the snapshot under another name with --as", target)
	case a.wantsReplaced(name):
		return a.replace(name, o)
	}
	return a.attach(target, o.detached)
}

func (a *app) lockedRebuild(name, target string, o resumeOptions) error {
	lock, err := a.lockRestore(target)
	if err != nil {
		return err
	}
	defer lock.Release()
	return a.rebuild(name, target, o)
}

// wantsReplaced reports whether the running session called name is a new one
// that took the saved session's name, and the user wants the saved one back.
func (a *app) wantsReplaced(name string) bool {
	saved, err := a.store.Load(name)
	live, ok := a.running()[name]
	if err != nil || !ok || saved.SameOrigin(live.Origin) {
		return false
	}
	if !a.interactive {
		a.warnf("the running %s is a new session, not the saved one; run `tmuxresume resume %s` in a terminal to replace it", name, shell.Quote(name))
		return false
	}
	return a.confirm(fmt.Sprintf("The running %s is a new session with %s, not the saved one with %s from %s. Replace it?",
		name, count(live.Windows, "window"), count(len(saved.Windows), "window"), ago(time.Since(saved.SavedAt))))
}

func (a *app) replace(name string, o resumeOptions) error {
	if err := a.swapIn(name, o); err != nil {
		return err
	}
	return a.attach(name, o.detached)
}

// swapIn rebuilds the saved session in place of the running one of the same
// name. The running one is renamed aside and closed last, because tmuxresume
// may be running inside it.
func (a *app) swapIn(name string, o resumeOptions) error {
	aside := name + "-replaced"
	for i := 2; a.tmux.HasSession(aside); i++ {
		aside = fmt.Sprintf("%s-replaced-%d", name, i)
	}
	hold, err := a.store.LockRestore(aside, time.Second)
	if err != nil {
		return err
	}
	defer hold.Release()
	if _, err := a.tmux.Run("rename-session", "-t", "="+name, aside); err != nil {
		return err
	}
	if err := a.lockedRebuild(name, name, o); err != nil {
		_, _ = a.tmux.Run("rename-session", "-t", "="+aside, name)
		return err
	}
	if o.onStart && !a.idle(aside) {
		a.warnf("kept %s: it was used while %s was being restored", aside, name)
		return nil
	}
	a.handOver(aside, name)
	return nil
}

// lockRestore makes concurrent resumes of one session, such as two terminals
// opening at login, take turns: the second waits and then finds the session
// running.
func (a *app) lockRestore(target string) (*store.Lock, error) {
	return a.takeTurn(target, func(d time.Duration) (*store.Lock, error) { return a.store.LockRestore(target, d) })
}

func (a *app) lockGroup(name, group string) (*store.Lock, error) {
	return a.takeTurn(name+"'s group", func(d time.Duration) (*store.Lock, error) { return a.store.LockGroup(group, d) })
}

func (a *app) lockLinks(name string) (*store.Lock, error) {
	return a.takeTurn("a window linked into "+name, a.store.LockLinks)
}

func (a *app) takeTurn(what string, lock func(time.Duration) (*store.Lock, error)) (*store.Lock, error) {
	l, err := lock(time.Second)
	if errors.Is(err, store.ErrLocked) {
		fmt.Fprintf(a.errOut, "Waiting for another tmuxresume to finish restoring %s...\n", what)
		l, err = lock(time.Minute)
	}
	if errors.Is(err, store.ErrLocked) {
		return nil, fmt.Errorf("%s is still being restored by another tmuxresume", what)
	}
	return l, err
}

func (a *app) rebuild(name, target string, o resumeOptions) error {
	if !o.dryRun && a.tmux.HasSession(target) {
		return nil
	}
	var runner restore.Runner = a.tmux
	if o.dryRun {
		runner = &restore.DryRun{Out: a.out}
	}
	if o.create && o.snapshot == "" && !a.saved(name) {
		if _, err := runner.Run("new-session", "-d", "-s", target); err != nil || o.dryRun {
			return err
		}
		a.startWatcher()
		return nil
	}
	snap, err := a.load(name, o.snapshot)
	if err != nil {
		return err
	}
	if o.snapshot != "" {
		snap = apart(snap)
	}
	if snap.Group != "" && !o.dryRun {
		lock, err := a.lockGroup(target, snap.Group)
		if err != nil {
			return err
		}
		defer lock.Release()
	}
	if snap.Linked() && !o.dryRun {
		lock, err := a.lockLinks(target)
		if err != nil {
			return err
		}
		defer lock.Release()
	}
	var live []tmux.Pane
	if snap.Group != "" || snap.Linked() {
		if live, err = a.tmux.Panes(); err != nil && !errors.Is(err, tmux.ErrNoServer) {
			return err
		}
	}
	host := groupHost(snap.Group, o.built, live)
	opts := restore.Options{
		Name:  target,
		Runs:  a.cfg.Runs,
		Warnf: a.warnf,
		Pace:  o.pace,
		Start: a.paneStart(name, snap.Instance),
		Links: windowLinks(o.links, live),
	}
	if host != "" {
		err = restore.Join(runner, snap, host, opts)
	} else {
		err = restore.Restore(runner, snap, opts)
	}
	if err != nil {
		return err
	}
	if snap.Group != "" && o.built != nil {
		o.built[snap.Group] = target
	}
	if !o.dryRun {
		a.startWatcher()
	}
	return nil
}

// apart makes an older snapshot come back as a copy, apart from the sessions
// it shared windows with then.
func apart(s snapshot.Snapshot) snapshot.Snapshot {
	s.Group = ""
	s.Windows = slices.Clone(s.Windows)
	for i := range s.Windows {
		s.Windows[i].Link = ""
	}
	return s
}

// groupHost returns a running session in the session group, which a session
// saved in it joins rather than building the group's windows again.
func groupHost(group string, built map[string]string, live []tmux.Pane) string {
	if group == "" {
		return ""
	}
	if host, ok := built[group]; ok {
		return host
	}
	for _, p := range live {
		if p.Group == group {
			return p.SessionName
		}
	}
	return ""
}

// windowLinks adds the windows running to the linked windows rebuilt so far,
// for a restore to link rather than build again.
func windowLinks(built map[string]string, live []tmux.Pane) map[string]string {
	if built == nil {
		built = map[string]string{}
	}
	for _, p := range live {
		built[p.Link] = p.WindowID
	}
	return built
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
	built, links := map[string]string{}, map[string]string{}
	var errs []error
	restored := 0
	for _, s := range snaps {
		if _, ok := running[s.Session]; ok || !a.cfg.Tracks(s.Session) {
			continue
		}
		if err := a.resume(s.Session, resumeOptions{detached: true, dryRun: o.dryRun, pace: agentPace, built: built, links: links}); err != nil {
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
		fmt.Fprintf(a.out, "%s is ready. Attach with: %s\n", name, shell.Join(append([]string{"tmux"}, a.tmux.Args("attach", "-t", name)...)))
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

func (a *app) pick() error {
	p, do, err := a.menu()
	if err != nil {
		return err
	}
	if len(p.Rows) == 0 {
		return a.list()
	}
	i, ok, err := a.choose(p)
	if err != nil || !ok {
		return err
	}
	return do(i)
}

// menu offers the saved sessions to resume and, below them, the windows and
// panes that were closed in running ones.
func (a *app) menu() (picker.Picker, func(int) error, error) {
	snaps, err := a.store.List()
	if err != nil {
		return picker.Picker{}, nil, err
	}
	items, err := a.closed()
	if err != nil {
		a.warnf("%v", err)
	}
	running := a.running()
	p := sessionPicker(snaps, running)
	if len(snaps) > 0 && len(items) > 0 {
		p.Headings = map[int]string{len(snaps): "Closed recently"}
	}
	if len(items) > 0 {
		p.Rows = append(p.Rows, closedRows(items)...)
	}
	p.Remove = &picker.Removal{
		Label: "forget",
		Check: func(i int) (string, bool) {
			if i >= len(snaps) {
				return "", false
			}
			return forgetQuestion(snaps[i], running, a.cfg.Tracks)
		},
		Do: func(i int) error {
			if err := a.forgetSaved(snaps[i]); err != nil {
				return err
			}
			snaps = slices.Delete(snaps, i, i+1)
			return nil
		},
	}
	do := func(i int) error {
		if i < len(snaps) {
			return a.resume(snaps[i].Session, resumeOptions{})
		}
		return a.reopen(items[i-len(snaps)])
	}
	return p, do, nil
}

// forgetQuestion asks before forgetting a saved session, or says why a
// running one can't be: the watcher would only save it again.
func forgetQuestion(s snapshot.Snapshot, running map[string]tmux.Session, tracks func(string) bool) (string, bool) {
	switch status(s, running) {
	case "running":
		if tracks(s.Session) {
			return s.Session + " is running; close it in tmux first", false
		}
	case "saved (name in use)":
		return "Forget the saved " + s.Session + "? The running one stays.  y/n", true
	}
	return "Forget " + s.Session + " and its history?  y/n", true
}

// forgetSaved forgets a session after checking again, since the picker
// opened, that it hasn't been saved since or started being recorded.
func (a *app) forgetSaved(s snapshot.Snapshot) error {
	now, err := a.store.Load(s.Session)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err != nil:
		return err
	case !now.SavedAt.Equal(s.SavedAt) || now.Origin != s.Origin:
		return fmt.Errorf("%s was saved again; open the picker again", s.Session)
	}
	if _, ok := forgetQuestion(now, a.running(), a.cfg.Tracks); !ok || a.store.Restoring(s.Session) {
		return fmt.Errorf("%s is running; close it in tmux first", s.Session)
	}
	if err := a.store.Forget(s.Session); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

func sessionPicker(snaps []snapshot.Snapshot, running map[string]tmux.Session) picker.Picker {
	if len(snaps) == 0 {
		return picker.Picker{Prompt: "Reopen which?"}
	}
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, s := range snaps {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.Session, contentsOf(s, false), ago(time.Since(s.SavedAt)), status(s, running))
	}
	_ = tw.Flush()
	rows := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	for i, r := range rows {
		rows[i] = strings.TrimRight(r, " ")
	}
	return picker.Picker{Prompt: "Resume which session?", Rows: rows}
}
