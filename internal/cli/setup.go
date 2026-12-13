package cli

import (
	"cmp"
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

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/config"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

func initCmd(a *app) *cobra.Command {
	var yes bool
	var file string
	cmd := &cobra.Command{
		Use:               "init",
		Short:             "Start recording: add the watcher to tmux.conf and start it now",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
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
	conf := string(data)
	existing := strings.TrimSpace(watchLinePattern.FindString(conf))

	switch {
	case pluginPattern.MatchString(conf):
		fmt.Fprintln(a.out, a.style.done(tildify(file)+" loads the tmuxresume plugin, which starts the watcher."))
	case existing == watchLine:
		fmt.Fprintln(a.out, a.style.done(tildify(file)+" already starts the watcher."))
	case !yes && !a.confirm(a.initPrompt(tildify(file), existing)):
		fmt.Fprintln(a.out, a.style.warn("Left tmux.conf alone. Recording stops when tmux exits until the line is added."))
	default:
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := writeFile(file, []byte(withWatchLine(conf))); err != nil {
			return err
		}
		fmt.Fprintln(a.out, a.style.done("Updated "+tildify(file)+"."))
	}
	if _, err := exec.LookPath("tmuxresume"); err != nil {
		a.warnf("tmuxresume is not on your PATH, so tmux won't be able to start it. Put it in a directory on your PATH.")
	}
	if !yes {
		if err := a.offerImport(); err != nil {
			return err
		}
	}
	continuum := a.continuumRestores(conf)
	details := []string{"This also starts the Claude Code, Codex and OpenCode sessions they had open."}
	if continuum {
		details = append(details, "tmux-continuum also restores sessions when tmux starts (@continuum-restore is on).")
	}
	switch {
	case !yes && !a.cfg.Restore.OnStart && a.confirm(a.style.question("Bring your saved sessions back on their own whenever tmux starts?", details...)):
		if err := a.setConfig("restore", "on_start", "true"); err != nil {
			return err
		}
		fmt.Fprintln(a.out, a.style.done("Turned on restore on start in "+tildify(a.cfgPath)+"."))
		if continuum {
			fmt.Fprintln(a.out, a.style.warn(continuumClash))
		}
	case a.cfg.Restore.OnStart && continuum:
		fmt.Fprintln(a.out, "\n"+a.style.warn(continuumClash))
	}
	if !yes && a.cfg.Restore.Scrollback == 0 && a.confirm(a.style.question("Also bring back what your panes showed, such as the last test run?",
		"It is kept on disk, readable only by you, and may include secrets that were printed.")) {
		if err := a.setConfig("restore", "scrollback", strconv.Itoa(defaultScrollback)); err != nil {
			return err
		}
		fmt.Fprintln(a.out, a.style.done(fmt.Sprintf("Turned on scrollback in %s: the last %d lines of each pane come back.", tildify(a.cfgPath), defaultScrollback)))
	}

	_, err = a.tmux.Sessions()
	running := !errors.Is(err, tmux.ErrNoServer)
	if running {
		if err := a.choosePickerKey(yes); err != nil {
			return err
		}
	}
	if _, err := os.Stat(a.cfgPath); errors.Is(err, fs.ErrNotExist) {
		if err := a.writeConfig(config.Template); err != nil {
			return err
		}
	}
	fmt.Fprintln(a.out, "\n"+a.style.dim(a.settingsNote()))

	if !running {
		fmt.Fprintln(a.out, a.style.done("Recording starts the next time tmux starts."))
		return nil
	}
	switch v := a.watcherVersion(); {
	case !a.store.WatcherRunning():
		if err := a.ensureWatcher(); err != nil {
			return err
		}
		fmt.Fprintln(a.out, a.style.done("Recording the running tmux server. See saved sessions with `tmuxresume ls`."))
	case v == "":
		fmt.Fprintln(a.out, a.style.warn("An older tmuxresume is recording this tmux server; restart tmux to switch to "+a.version+"."))
	case v != a.version:
		fmt.Fprintln(a.out, a.style.done("Recording with "+v+", which switches to "+a.version+" by itself."))
	default:
		fmt.Fprintln(a.out, a.style.done("Already recording the running tmux server. See saved sessions with `tmuxresume ls`."))
	}
	if key, bound := a.cfg.Picker.Key, a.binding(a.cfg.Picker.Key); key != "" && a.hasPopups() && (bound == "" || isPicker(bound)) {
		fmt.Fprintf(a.out, "Inside tmux, prefix + %s opens them.\n", key)
	}
	return nil
}

var spareKeys = []string{"B", "G", "V", "Z", "O"}

// choosePickerKey offers another key for the picker when the configured one
// is bound to something else in tmux.
func (a *app) choosePickerKey(yes bool) error {
	key := a.cfg.Picker.Key
	if key == "" {
		return nil
	}
	if !a.hasPopups() {
		fmt.Fprintln(a.out, "\nThis tmux has no popups (they need tmux 3.2), so open the picker by running `tmuxresume` in a terminal.")
		return nil
	}
	bound := a.binding(key)
	if bound == "" || isPicker(bound) {
		return nil
	}
	taken := fmt.Sprintf("prefix + %s is already bound in tmux (%s).", key, boundCommand(bound, key))
	if yes {
		fmt.Fprintln(a.out, "\n"+a.style.warn(taken+" Choose a key for the picker under [picker] in "+tildify(a.cfgPath)+"."))
		return nil
	}
	spare := ""
	for _, k := range spareKeys {
		if a.binding(k) == "" {
			spare = k
			break
		}
	}
	prompt := "\n" + a.style.warn(taken) + a.style.question("Which key should open the session picker?") + " "
	if spare != "" {
		prompt += "[" + spare + "] "
	}
	choice := cmp.Or(a.ask(prompt), spare)
	switch bound := a.binding(choice); {
	case choice == "":
		fmt.Fprintln(a.out, a.style.warn("Left the picker without a key; choose one under [picker] in "+tildify(a.cfgPath)+"."))
		return nil
	case bound != "" && !isPicker(bound):
		fmt.Fprintln(a.out, a.style.warn(fmt.Sprintf("prefix + %s is taken too (%s); choose a key under [picker] in %s.", choice, boundCommand(bound, choice), tildify(a.cfgPath))))
		return nil
	}
	if err := a.setConfig("picker", "key", strconv.Quote(choice)); err != nil {
		return err
	}
	a.cfg.Picker.Key = choice
	fmt.Fprintln(a.out, a.style.done("The picker opens with prefix + "+choice+"."))
	return nil
}

// boundCommand is what a `list-keys` line runs, without the binding itself.
func boundCommand(binding, key string) string {
	f := strings.Fields(binding)
	for i := 0; i+2 < len(f); i++ {
		if f[i] == "prefix" && f[i+1] == key {
			return strings.Join(f[i+2:], " ")
		}
	}
	return strings.TrimSpace(binding)
}

func (a *app) setConfig(table, key, value string) error {
	content, err := a.configText()
	if err != nil {
		return err
	}
	return a.writeConfig(config.Set(content, table, key, value))
}

// settingsNote says where the settings are. Only a file written from the
// template lists them all; an older one points at the README instead.
func (a *app) settingsNote() string {
	header, _, _ := strings.Cut(config.Template, "\n")
	if data, err := os.ReadFile(a.cfgPath); err == nil && !strings.Contains(string(data), header) {
		return "Your settings are in " + tildify(a.cfgPath) + "; every setting is described at github.com/Dev-Bilaspure/tmuxresume#configuration."
	}
	return "Every setting is listed in " + tildify(a.cfgPath) + "."
}

// configText is the config file to edit, or the template when there's none
// yet, so the first setting written comes with all the others listed.
func (a *app) configText() (string, error) {
	data, err := os.ReadFile(a.cfgPath)
	if errors.Is(err, fs.ErrNotExist) {
		return config.Template, nil
	}
	return string(data), err
}

func (a *app) initPrompt(file, existing string) string {
	if existing == "" {
		return strings.TrimPrefix(a.style.question("Add this line to "+file+"?",
			"It starts the watcher that records your sessions whenever tmux starts,",
			"and does nothing on a machine without tmuxresume."), "\n") + "\n\n  " + watchLine + "\n\n"
	}
	return strings.TrimPrefix(a.style.question("Update the tmuxresume line in "+file+"?"), "\n") + "\n\n  - " + existing + "\n  + " + watchLine + "\n\n"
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

// The watcher finds its server through $TMUX, which tmux sets for run-shell
// jobs, and tmuxresume is looked up on PATH so a synced tmux.conf works on
// every machine.
const watchLine = `run-shell -b 'command -v tmuxresume >/dev/null && tmuxresume watch'`

var (
	watchLinePattern = regexp.MustCompile(`(?m)^[ \t]*run(-shell)?\b.*tmuxresume.*\bwatch\b.*$`)
	pluginPattern    = regexp.MustCompile(`(?m)^[ \t]*set(-option)?\b.*@plugin\b.*\btmuxresume\b`)
)

func startsWatcher(conf string) bool {
	return watchLinePattern.MatchString(conf) || pluginPattern.MatchString(conf)
}

var tpmLine = regexp.MustCompile(`(?m)^\s*run(-shell)?\b.*tpm`)

// withWatchLine replaces an older watcher line, or adds one above TPM's run
// line, which TPM wants last.
func withWatchLine(conf string) string {
	if loc := watchLinePattern.FindStringIndex(conf); loc != nil {
		return conf[:loc[0]] + watchLine + conf[loc[1]:]
	}
	block := "# tmuxresume: record sessions so they can be restored after a restart\n" + watchLine + "\n"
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
		Use:               "doctor",
		Short:             "Check that recording works",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(*cobra.Command, []string) error {
			a.doctor()
			return nil
		},
	}
}

func (a *app) doctor() {
	check := func(ok bool, name, detail string) {
		line := fmt.Sprintf("%-10s %s", name, detail)
		if ok {
			fmt.Fprintln(a.out, a.style.done(line))
		} else {
			fmt.Fprintln(a.out, a.style.bad(line))
		}
	}

	version, err := a.tmux.Version()
	check(err == nil, "tmux", cmp.Or(version, "not found in PATH"))

	conf := tmuxConf()
	data, _ := os.ReadFile(conf)
	sessions, err := a.tmux.Sessions()
	switch {
	case errors.Is(err, tmux.ErrNoServer):
		check(true, "server", fmt.Sprintf("not running (socket %q)", a.tmux.Label()))
	case err != nil:
		check(false, "server", err.Error())
	default:
		check(true, "server", fmt.Sprintf("running with %d sessions (socket %q)", len(sessions), a.tmux.Label()))
		switch v := a.watcherVersion(); {
		case a.store.WatcherRunning() && v == a.version:
			check(true, "watcher", "recording")
		case a.store.WatcherRunning() && v == "":
			check(false, "watcher", "recording with an older tmuxresume; restart tmux to switch to "+a.version)
		case a.store.WatcherRunning():
			check(true, "watcher", "recording with "+v+"; it switches to "+a.version+" by itself")
		case startsWatcher(string(data)):
			check(false, "watcher", "not running; tmux may not find tmuxresume on its PATH (try: tmux run 'command -v tmuxresume')")
		default:
			check(false, "watcher", "not running; run `tmuxresume init`")
		}
	}

	switch line := strings.TrimSpace(watchLinePattern.FindString(string(data))); {
	case pluginPattern.Match(data):
		check(true, "tmux.conf", tildify(conf)+" loads the tmuxresume plugin")
	case line == watchLine:
		check(true, "tmux.conf", tildify(conf)+" starts the watcher")
	case line == "":
		check(false, "tmux.conf", tildify(conf)+" doesn't start the watcher; run `tmuxresume init`")
	default:
		check(false, "tmux.conf", tildify(conf)+" has an outdated tmuxresume line; run `tmuxresume init` to update it")
	}

	dir := agent.ClaudeConfigDir()
	if running, err := agent.RunningClaude(dir); err != nil {
		check(false, "claude", err.Error())
	} else {
		check(true, "claude", fmt.Sprintf("%d running sessions found in %s", len(running), tildify(dir)))
	}

	if _, err := os.Stat(a.cfgPath); err == nil {
		check(true, "config", tildify(a.cfgPath))
	} else {
		check(true, "config", "using defaults; `tmuxresume init` writes "+tildify(a.cfgPath)+" with every setting listed")
	}
	tracking := "all sessions"
	if !a.cfg.TracksAll() {
		tracking = strings.Join(a.cfg.Track, ", ")
	}
	check(true, "tracking", tracking)
	switch {
	case a.cfg.Restore.OnStart && a.continuumRestores(string(data)):
		check(false, "restore", "sessions come back when tmux starts, but tmux-continuum's @continuum-restore is on too; turn one off")
	case a.cfg.Restore.OnStart:
		check(true, "restore", "sessions come back when tmux starts")
	default:
		check(true, "restore", "by hand with `tmuxresume resume` (set on_start under [restore] to automate)")
	}
	if n := a.cfg.Restore.Scrollback; n > 0 {
		check(true, "scrollback", fmt.Sprintf("the last %d lines of each pane come back", n))
	} else {
		check(true, "scrollback", "off (set scrollback under [restore] to bring pane output back)")
	}
	if a.store.WatcherRunning() {
		ok, detail := a.pickerStatus()
		check(ok, "picker", detail)
	}
	check(true, "state", tildify(a.store.Dir))
}
