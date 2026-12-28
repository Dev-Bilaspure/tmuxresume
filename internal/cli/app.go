package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/capture"
	"github.com/Dev-Bilaspure/tmuxresume/internal/config"
	"github.com/Dev-Bilaspure/tmuxresume/internal/picker"
	"github.com/Dev-Bilaspure/tmuxresume/internal/proc"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

type app struct {
	tmux    tmux.Client
	store   store.Store
	cfg     config.Config
	cfgPath string
	self    string
	version string

	in          io.Reader
	answers     *bufio.Reader
	out, errOut io.Writer
	interactive bool
	style       style
}

func (a *app) setup(socketName, socketPath string) error {
	a.tmux = tmux.FromEnv(socketName, socketPath)
	root, err := store.DefaultRoot()
	if err != nil {
		return err
	}
	a.store = store.Store{Dir: a.stateDir(root), Warnf: a.warnf}
	a.cfgPath = config.Path()
	a.cfg, err = config.Load(a.cfgPath)
	return err
}

// stateDir is the directory the server's sessions are kept in. A socket
// outside tmux's own directory was once known by its name alone, and takes
// that directory over, unless it belongs to a server started with -L.
func (a *app) stateDir(root string) string {
	dir := filepath.Join(root, a.tmux.Key())
	old := filepath.Join(root, a.tmux.Label())
	if old == dir {
		return dir
	}
	if _, err := (tmux.Client{Name: a.tmux.Label()}).Sessions(); !errors.Is(err, tmux.ErrNoServer) {
		return dir
	}
	return store.Migrate(old, dir)
}

func (a *app) capture() ([]capture.Session, error) {
	panes, err := a.tmux.Panes()
	if err != nil {
		return nil, err
	}
	procs, err := proc.Load()
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	c := capture.Capturer{Procs: procs, Agents: agent.Load(), Host: host, Now: time.Now(), Path: a.panePath(), Self: a.self}
	return c.Sessions(panes), nil
}

// panePath is the PATH tmux starts new panes with.
func (a *app) panePath() string {
	out, err := a.tmux.Run("show-environment", "-g", "PATH")
	if path, ok := strings.CutPrefix(out, "PATH="); ok && err == nil {
		return path
	}
	return ""
}

func (a *app) load(name, id string) (snapshot.Snapshot, error) {
	if id != "" {
		return a.store.LoadHistory(name, id)
	}
	snap, err := a.store.Load(name)
	if errors.Is(err, store.ErrNotFound) {
		return snap, fmt.Errorf("no saved session named %q (see tmuxresume ls)", name)
	}
	return snap, err
}

func (a *app) running() map[string]tmux.Session {
	sessions, _ := a.tmux.Sessions()
	return byName(sessions)
}

func byName(sessions []tmux.Session) map[string]tmux.Session {
	running := map[string]tmux.Session{}
	for _, s := range sessions {
		running[s.Name] = s
	}
	return running
}

func (a *app) ensureWatcher() error {
	if a.self == "" || a.store.WatcherRunning() {
		return nil
	}
	_, err := a.tmux.Run("run-shell", "-b", a.command()+" watch")
	return err
}

// watcherVersion is the version of the watcher recording the server, or ""
// for one too old to say.
func (a *app) watcherVersion() string {
	v, _ := a.tmux.Run("show-options", "-gqv", tmux.WatcherOption)
	return v
}

func (a *app) warnf(format string, args ...any) {
	fmt.Fprintf(a.errOut, "warning: "+format+"\n", args...)
}

func (a *app) confirm(prompt string) bool {
	if !strings.HasSuffix(prompt, "\n") {
		prompt += " "
	}
	answer := strings.ToLower(a.ask(prompt + "[y/N] "))
	return answer == "y" || answer == "yes"
}

func (a *app) ask(prompt string) string {
	fmt.Fprint(a.out, prompt)
	if a.answers == nil {
		a.answers = bufio.NewReader(a.in)
	}
	line, _ := a.answers.ReadString('\n')
	return strings.TrimSpace(line)
}

func (a *app) choose(p picker.Picker) (int, bool, error) {
	if f, ok := a.in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fd := int(f.Fd())
		state, err := term.MakeRaw(fd)
		if err != nil {
			return 0, false, err
		}
		defer func() { _ = term.Restore(fd, state) }()
		p.Width, p.Height, _ = term.GetSize(fd)
	}
	i, ok := p.Run(a.in, a.out)
	return i, ok, nil
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func ago(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

// savedAt says when a snapshot was saved, to the second and in local time,
// so that snapshots taken minutes apart can be told apart.
func savedAt(t time.Time) string {
	return stamp(t, time.Now()) + " (" + ago(time.Since(t)) + ")"
}

func stamp(t, now time.Time) string {
	t = t.Local()
	if t.Year() != now.Local().Year() {
		return t.Format("Jan 2 2006 at 15:04:05")
	}
	return t.Format("Jan 2 at 15:04:05")
}

func tildify(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return filepath.Join("~", rest)
	}
	return path
}
