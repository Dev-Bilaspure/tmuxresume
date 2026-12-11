package cli

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
)

const popupArgs = " popup -c '#{client_name}'"

func popupCmd(a *app) *cobra.Command {
	var client string
	cmd := &cobra.Command{
		Use:    "popup",
		Short:  "Open the session picker in a tmux popup",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE:   func(*cobra.Command, []string) error { return a.popup(client) },
	}
	cmd.Flags().StringVarP(&client, "client", "c", "", "tmux client to open it on")
	return cmd
}

// popup opens the picker in a popup sized to fit it. A failed resume keeps
// the popup open so the error can be read.
func (a *app) popup(client string) error {
	snaps, err := a.store.List()
	if err != nil {
		return err
	}
	if len(snaps) == 0 {
		_, err := a.tmux.Run("display-message", "-c", client, "tmuxresume: no saved sessions yet")
		return err
	}
	size, err := a.tmux.Run("display-message", "-p", "-c", client, "#{client_width} #{client_height}")
	if err != nil {
		return err
	}
	var cw, ch int
	if _, err := fmt.Sscan(size, &cw, &ch); err != nil {
		return fmt.Errorf("client size %q: %w", size, err)
	}
	w, h := sessionPicker(snaps, a.running()).Size()
	_, err = a.tmux.Wait("display-popup", "-c", client, "-EE",
		"-w", strconv.Itoa(min(w+2, cw)), "-h", strconv.Itoa(min(h+2, ch)), a.command())
	return err
}

// command is how tmux should run tmuxresume: by name when it is on tmux's
// PATH, so upgrades take effect, and by path otherwise.
func (a *app) command() string {
	if _, err := exec.LookPath("tmuxresume"); err == nil || a.self == "" {
		return "tmuxresume"
	}
	return shell.Quote(a.self)
}

// bindPicker binds prefix + key to the popup, unless the key is already
// bound to something else.
func (a *app) bindPicker(key string) {
	if key == "" || !a.hasPopups() {
		return
	}
	if bound := a.binding(key); bound != "" && !isPicker(bound) {
		a.warnf("prefix + %s is taken, so the picker has no key; choose another under [picker] in %s", key, tildify(a.cfgPath))
		return
	}
	if _, err := a.tmux.Run("bind-key", "-T", "prefix", key, "run-shell", "-b", a.command()+popupArgs); err != nil {
		a.warnf("could not bind prefix + %s: %v", key, err)
	}
}

func (a *app) unbindPicker(key string) {
	if key != "" && isPicker(a.binding(key)) {
		_, _ = a.tmux.Run("unbind-key", "-T", "prefix", key)
	}
}

func (a *app) pickerStatus() (bool, string) {
	key := a.cfg.Picker.Key
	if key == "" {
		return true, "no key (set key under [picker])"
	}
	if !a.hasPopups() {
		return true, "needs tmux 3.2 or newer for popups"
	}
	switch bound := a.binding(key); {
	case isPicker(bound):
		return true, "prefix + " + key
	case bound != "":
		return false, "prefix + " + key + " is bound to something else; choose another key under [picker]"
	}
	return false, "prefix + " + key + " is free but not bound; the watcher binds it when it starts"
}

func (a *app) binding(key string) string {
	out, _ := a.tmux.Run("list-keys", "-T", "prefix", key)
	return out
}

func (a *app) hasPopups() bool {
	_, err := a.tmux.Run("list-commands", "display-popup")
	return err == nil
}

func isPicker(binding string) bool {
	return strings.Contains(binding, "tmuxresume") && strings.Contains(binding, " popup -c ")
}
