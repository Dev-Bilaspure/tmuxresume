package cli

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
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
	p, _, err := a.menu()
	if err != nil {
		return err
	}
	if len(p.Rows) == 0 {
		_, err := a.tmux.Run("display-message", "-t", client, "tmuxresume: no saved sessions yet")
		return err
	}
	cw, ch, err := a.clientSize(client)
	if err != nil {
		return err
	}
	w, h := p.Size()
	_, err = a.tmux.Wait("display-popup", "-c", client, "-EE",
		"-w", strconv.Itoa(min(w+2, cw)), "-h", strconv.Itoa(min(h+2, ch)), a.command())
	return err
}

// clientSize looks a client up in list-clients. tmux 3.2 rejects
// display-message with -c and a format, which newer versions accept.
func (a *app) clientSize(client string) (w, h int, err error) {
	out, err := a.tmux.Run("list-clients", "-F", "#{client_name}"+tmux.Sep+"#{client_width}"+tmux.Sep+"#{client_height}")
	if err != nil {
		return 0, 0, err
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, tmux.Sep)
		if len(f) != 3 || f[0] != client {
			continue
		}
		w, errW := strconv.Atoi(f[1])
		h, errH := strconv.Atoi(f[2])
		if errW == nil && errH == nil {
			return w, h, nil
		}
	}
	return 0, 0, fmt.Errorf("no tmux client %s", client)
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
