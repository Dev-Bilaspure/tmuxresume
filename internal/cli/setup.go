package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/claude"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

func initCmd(a *app) *cobra.Command {
	var yes bool
	var file string
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Start recording: add the watcher to tmux.conf and start it now",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return a.init(file, yes)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "don't ask before editing tmux.conf")
	cmd.Flags().StringVar(&file, "file", "", "tmux config to edit (default: the one tmux loads)")
	return cmd
}

func (a *app) init(file string, yes bool) error {
	if file == "" {
		file = tmuxConf()
	}
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if startsWatcher(string(data)) {
		fmt.Fprintf(a.out, "%s already starts the watcher.\n", tildify(file))
	} else {
		line, err := watchLine()
		if err != nil {
			return err
		}
		if !yes && !a.confirm(fmt.Sprintf("Add this to %s?\n\n  %s\n\n", tildify(file), line)) {
			fmt.Fprintln(a.out, "Left tmux.conf alone. Recording stops when tmux exits until the line is added.")
		} else {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(file, []byte(addWatchLine(string(data), line)), 0o644); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Updated %s.\n", tildify(file))
		}
	}

	if _, err := a.tmux.Sessions(); errors.Is(err, tmux.ErrNoServer) {
		fmt.Fprintln(a.out, "Recording starts the next time tmux starts.")
		return nil
	}
	if err := a.ensureWatcher(); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "Recording the running tmux server. See saved sessions with `tmuxresume ls`.")
	return nil
}

func tmuxConf() string {
	home, _ := os.UserHomeDir()
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	candidates := []string{
		filepath.Join(home, ".tmux.conf"),
		filepath.Join(xdg, "tmux", "tmux.conf"),
		filepath.Join(home, ".config", "tmux", "tmux.conf"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return candidates[0]
}

var watchLinePattern = regexp.MustCompile(`(?m)^\s*run(-shell)?\b.*tmuxresume.*\bwatch\b`)

func startsWatcher(conf string) bool {
	return watchLinePattern.MatchString(conf)
}

func watchLine() (string, error) {
	exe, err := exec.LookPath("tmuxresume")
	if err != nil || !sameFile(exe) {
		if exe, err = os.Executable(); err != nil {
			return "", err
		}
	}
	if exe, err = filepath.Abs(exe); err != nil {
		return "", err
	}
	if strings.ContainsAny(exe, `'"$\`) {
		return "", fmt.Errorf("can't reference %s from tmux.conf; install tmuxresume to a simpler path", exe)
	}
	if strings.ContainsAny(exe, " \t") {
		exe = strconv.Quote(exe)
	}
	return fmt.Sprintf(`run-shell -b '%s -S "#{socket_path}" watch'`, exe), nil
}

func sameFile(path string) bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	a, errA := os.Stat(path)
	b, errB := os.Stat(self)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

var tpmLine = regexp.MustCompile(`(?m)^\s*run(-shell)?\b.*tpm`)

// addWatchLine puts the watcher above TPM's run line, which TPM wants last.
func addWatchLine(conf, line string) string {
	block := "# tmuxresume: record sessions so they can be restored after a restart\n" + line + "\n"
	if loc := tpmLine.FindStringIndex(conf); loc != nil {
		return conf[:loc[0]] + block + "\n" + conf[loc[0]:]
	}
	if conf != "" && !strings.HasSuffix(conf, "\n") {
		conf += "\n"
	}
	if conf != "" {
		conf += "\n"
	}
	return conf + block
}

func doctorCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check that recording works",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			a.doctor()
			return nil
		},
	}
}

func (a *app) doctor() {
	check := func(ok bool, name, detail string) {
		mark := "✓"
		if !ok {
			mark = "✗"
		}
		fmt.Fprintf(a.out, "%s %-10s %s\n", mark, name, detail)
	}

	version, err := a.tmux.Version()
	check(err == nil, "tmux", firstNonEmpty(version, "not found in PATH"))

	sessions, err := a.tmux.Sessions()
	switch {
	case errors.Is(err, tmux.ErrNoServer):
		check(true, "server", fmt.Sprintf("not running (socket %q)", a.tmux.Label()))
	case err != nil:
		check(false, "server", err.Error())
	default:
		check(true, "server", fmt.Sprintf("running with %d sessions (socket %q)", len(sessions), a.tmux.Label()))
		if a.store.WatcherRunning() {
			check(true, "watcher", "recording")
		} else {
			check(false, "watcher", "not running; run `tmuxresume init`")
		}
	}

	conf := tmuxConf()
	data, _ := os.ReadFile(conf)
	if startsWatcher(string(data)) {
		check(true, "tmux.conf", tildify(conf)+" starts the watcher")
	} else {
		check(false, "tmux.conf", tildify(conf)+" doesn't start the watcher; run `tmuxresume init`")
	}

	running, err := claude.Running(claude.ConfigDir())
	if err != nil {
		check(false, "claude", err.Error())
	} else {
		check(true, "claude", fmt.Sprintf("%d running sessions found in %s", len(running), tildify(claude.ConfigDir())))
	}

	tracking := "all sessions"
	if !a.cfg.TracksAll() {
		tracking = strings.Join(a.cfg.Track, ", ")
	}
	if _, err := os.Stat(a.cfgPath); err != nil {
		tracking += " (no config file, using defaults)"
	}
	check(true, "tracking", tracking)
	check(true, "state", tildify(a.store.Dir))
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
