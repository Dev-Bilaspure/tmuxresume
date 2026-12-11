package cli

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

const (
	defaultScrollback = 2000
	scrollbackGap     = 5 * time.Second
)

func startPaneCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:    "start-pane <file>",
		Short:  "Show a restored pane's saved output, then start its shell",
		Args:   cobra.ExactArgs(1),
		Hidden: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			a.tmux = tmux.FromEnv("", "")
			return nil
		},
		RunE: func(_ *cobra.Command, args []string) error { return a.startPane(args[0]) },
	}
}

// startPane shows a pane's saved output and then becomes its shell, started
// the way tmux starts one: the default command if there is one, otherwise a
// login shell.
func (a *app) startPane(file string) error {
	if data, err := os.ReadFile(file); err == nil {
		_, _ = a.out.Write(data)
	}
	command := ""
	if pane := os.Getenv("TMUX_PANE"); pane != "" {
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

// paneStart starts a rebuilt pane by showing its saved output, when
// scrollback is on and some was saved.
func (a *app) paneStart(session, instance string) func(snapshot.Pane) []string {
	return func(p snapshot.Pane) []string {
		if a.cfg.Restore.Scrollback == 0 || a.self == "" || p.ID == "" || p.Program.Kind == snapshot.Agent {
			return nil
		}
		path := a.store.ScrollbackPath(session, instance, p.ID)
		if _, err := os.Stat(path); err != nil {
			return nil
		}
		return []string{a.self, "start-pane", path}
	}
}

func (a *app) dropScrollback() {
	if err := a.store.DropScrollback(); err != nil {
		a.warnf("delete saved pane output: %v", err)
	}
}
