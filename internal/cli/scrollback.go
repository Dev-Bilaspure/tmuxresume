package cli

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

const (
	defaultScrollback = 2000
	scrollbackGap     = 5 * time.Second
	layoutWait        = 2 * time.Second
	resizeWait        = 500 * time.Millisecond
)

func startPaneCmd(a *app) *cobra.Command {
	var wait bool
	cmd := &cobra.Command{
		Use:    "start-pane [file]",
		Short:  "Show a restored pane's saved output, then start its shell",
		Args:   cobra.MaximumNArgs(1),
		Hidden: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			a.tmux = tmux.FromEnv("", "")
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error {
			file := ""
			if len(args) == 1 {
				file = args[0]
			}
			return a.startPane(file, wait)
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "wait for the pane's window to be laid out")
	return cmd
}

// startPane shows a pane's saved output and then becomes its shell, started
// the way tmux starts one: the default command if there is one, otherwise a
// login shell. With wait, it first waits for the pane's final size, since
// output drawn at another width, the shell's prompt included, comes out
// garbled.
func (a *app) startPane(file string, wait bool) error {
	pane := os.Getenv("TMUX_PANE")
	if wait && pane != "" {
		a.waitForLayout(pane)
	}
	if file != "" {
		if data, err := os.ReadFile(file); err == nil {
			_, _ = a.out.Write(data)
		}
	}
	command := ""
	if pane != "" {
		_, _ = a.tmux.Run("set-option", "-p", "-t", pane, tmux.ShownOption, "1")
		command, _ = a.tmux.Run("display-message", "-p", "-t", pane, "#{default-command}")
	}
	sh := cmp.Or(os.Getenv("SHELL"), "/bin/sh")
	argv := []string{"-" + filepath.Base(sh)}
	if command != "" {
		argv = []string{filepath.Base(sh), "-c", command}
	}
	err := syscall.Exec(sh, argv, os.Environ())
	if sh != "/bin/sh" {
		err = syscall.Exec("/bin/sh", []string{"-sh"}, os.Environ())
	}
	return fmt.Errorf("start a shell: %w", err)
}

// waitForLayout waits until the pane's window is laid out and the terminal
// has caught up with the pane's final size, which tmux sets a moment later.
// tmux 3.0 can miss that last resize altogether, so it isn't waited for long.
func (a *app) waitForLayout(pane string) {
	var ready time.Time
	for deadline := time.Now().Add(layoutWait); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		out, err := a.tmux.Run("display-message", "-p", "-t", pane, "#{"+tmux.ReadyOption+"} #{pane_width} #{pane_height}")
		if err != nil {
			return
		}
		flag, size, _ := strings.Cut(out, " ")
		if flag != "1" {
			continue
		}
		if ready.IsZero() {
			ready = time.Now()
		}
		w, h, err := term.GetSize(int(os.Stdin.Fd()))
		if err != nil || size == fmt.Sprintf("%d %d", w, h) || time.Since(ready) > resizeWait {
			return
		}
	}
}

// paneStart starts a rebuilt pane through start-pane when it has to wait for
// its window's layout, or has saved output to show.
func (a *app) paneStart(session, instance string) func(snapshot.Pane, bool) []string {
	return func(p snapshot.Pane, wait bool) []string {
		if a.self == "" {
			return nil
		}
		args := []string{a.self, "start-pane"}
		if wait {
			args = append(args, "--wait")
		}
		if path := a.savedOutput(session, instance, p); path != "" {
			return append(args, path)
		}
		if wait {
			return args
		}
		return nil
	}
}

func (a *app) savedOutput(session, instance string, p snapshot.Pane) string {
	if a.cfg.Restore.Scrollback == 0 || p.ID == "" || p.Program.Kind == snapshot.Agent {
		return ""
	}
	path := a.store.ScrollbackPath(session, instance, p.ID)
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

func (a *app) dropScrollback() {
	if err := a.store.DropScrollback(); err != nil {
		a.warnf("delete saved pane output: %v", err)
	}
}
