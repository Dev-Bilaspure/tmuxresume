package restore

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

type Runner interface {
	Run(args ...string) (string, error)
}

type Options struct {
	Name       string
	Home       string
	Runs       func(command string) bool
	Agents     []agent.Agent
	DirExists  func(path string) bool
	Warnf      func(format string, args ...any)
	PromptWait time.Duration
	// Pace spaces out agent launches, so a big restore doesn't start them all
	// at once.
	Pace time.Duration
	// Start returns the command to start a pane with instead of the default
	// shell, or nil. It is used to show a pane's saved output first. A pane
	// that will be resized as its window is laid out is told to wait, and
	// tmux.ReadyOption is set on it once it has its final size.
	Start func(p snapshot.Pane, wait bool) []string
	// Links maps the link of each linked window already running to a tmux
	// target for it. Such a window is linked into the session rather than
	// built again. A successful Restore adds the linked windows it built.
	Links map[string]string
}

func (o *Options) fill() {
	if o.Runs == nil {
		o.Runs = func(string) bool { return false }
	}
	if o.Agents == nil {
		o.Agents = agent.Load()
	}
	if o.DirExists == nil {
		o.DirExists = func(p string) bool {
			info, err := os.Stat(p)
			return err == nil && info.IsDir()
		}
	}
	if o.Warnf == nil {
		o.Warnf = func(string, ...any) {}
	}
	if o.Home == "" {
		o.Home, _ = os.UserHomeDir()
	}
	if o.PromptWait == 0 {
		o.PromptWait = 3 * time.Second
	}
	if o.Start == nil {
		o.Start = func(snapshot.Pane, bool) []string { return nil }
	}
}

func Restore(r Runner, s snapshot.Snapshot, o Options) error {
	o.fill()
	var windows []snapshot.Window
	for _, w := range s.Windows {
		if len(w.Panes) > 0 {
			windows = append(windows, w)
		}
	}
	if len(windows) == 0 {
		return errors.New("snapshot has no windows")
	}
	b := builder{r: r, o: o, name: cmp.Or(o.Name, s.Session), origin: s.Origin, group: s.Group, links: maps.Clone(o.Links)}
	if b.links == nil {
		b.links = map[string]string{}
	}
	if err := b.restore(windows); err != nil {
		if b.created {
			_, _ = r.Run("kill-session", "-t", "="+b.name)
		}
		return err
	}
	if o.Links != nil {
		maps.Copy(o.Links, b.links)
	}
	return nil
}

// Join rebuilds s as a new session in the group of the running session host,
// which already has the group's windows and their programs. Only the window s
// had current is chosen.
func Join(r Runner, s snapshot.Snapshot, host string, o Options) error {
	o.fill()
	b := builder{r: r, o: o, name: cmp.Or(o.Name, s.Session), origin: s.Origin, group: s.Group}
	if _, err := r.Run("new-session", "-d", "-t", "="+host, "-s", b.name); err != nil {
		return err
	}
	if err := b.mark(); err != nil {
		_, _ = r.Run("kill-session", "-t", "="+b.name)
		return err
	}
	for _, w := range s.Windows {
		if !w.Active {
			continue
		}
		if _, err := r.Run("select-window", "-t", b.target(strconv.Itoa(w.Index))); err != nil {
			o.Warnf("%s: could not show window %d (%s): %v", b.name, w.Index, w.Name, err)
		}
	}
	return nil
}

type builder struct {
	r       Runner
	o       Options
	name    string
	origin  string
	group   string
	links   map[string]string
	created bool
	sh      *string
}

// shell is the shell commands are typed into: the one tmux starts panes with.
func (b *builder) shell() string {
	if b.sh == nil {
		out, _ := b.r.Run("show-options", "-gv", "default-shell")
		b.sh = &out
	}
	return *b.sh
}

type launch struct {
	pane    string
	program snapshot.Program
	shown   bool
}

func (b *builder) restore(windows []snapshot.Window) error {
	var launches []launch
	active := windows[0].Index
	for i, w := range windows {
		if w.Active {
			active = w.Index
		}
		if source, ok := b.links[w.Link]; ok && w.Link != "" {
			if err := b.link(w, source, i == 0); err != nil {
				return err
			}
			continue
		}
		l, _, err := b.build(w, i == 0)
		if err != nil {
			return err
		}
		launches = append(launches, l...)
		if w.Link != "" {
			b.links[w.Link] = b.target(strconv.Itoa(w.Index))
		}
	}
	if err := b.launchAll(launches); err != nil {
		return err
	}
	_, err := b.r.Run("select-window", "-t", b.target(strconv.Itoa(active)))
	return err
}

// ReopenWindow adds a closed window back to a running session, at its old
// index if that is free, and returns the pane to focus.
func ReopenWindow(r Runner, session string, w snapshot.Window, o Options) (string, error) {
	o.fill()
	if len(w.Panes) == 0 {
		return "", errors.New("window has no panes")
	}
	out, err := r.Run("list-windows", "-t", "="+session, "-F", "#{window_index}")
	if err != nil {
		return "", err
	}
	taken := strings.Fields(out)
	for slices.Contains(taken, strconv.Itoa(w.Index)) {
		w.Index++
	}
	b := builder{r: r, o: o, name: session}
	launches, focus, err := b.build(w, false)
	if err != nil {
		return "", err
	}
	return focus, b.launchAll(launches)
}

// ReopenPane splits pane i of a window back in beside the pane that was next
// to it, and puts the old layout back if the window's other panes are all
// still there.
func ReopenPane(r Runner, w snapshot.Window, i int, o Options) (string, error) {
	o.fill()
	b := builder{r: r, o: o}
	open, err := panesOf(r, w.ID)
	if err != nil {
		return "", err
	}
	target, before := neighbour(w.Panes, i, open)
	args := []string{"split-window", "-d"}
	if before {
		args = append(args, "-b")
	}
	start := o.Start(w.Panes[i], true)
	args = append(args, "-t", target, "-c", b.dir(w.Panes[i].Cwd), "-P", "-F", "#{pane_id}")
	pane, err := r.Run(append(args, start...)...)
	if err != nil {
		return "", err
	}
	want := make([]string, len(w.Panes))
	for j, p := range w.Panes {
		want[j] = p.ID
	}
	want[i] = pane
	if now, err := panesOf(r, w.ID); err == nil && slices.Equal(now, want) && w.Layout != "" {
		if _, err := r.Run("select-layout", "-t", pane, w.Layout); err != nil {
			o.Warnf("window %s: kept the new split: %v", w.Name, err)
		}
	}
	if err := b.ready([]string{pane}); err != nil {
		return pane, err
	}
	return pane, b.launch(launch{pane, w.Panes[i].Program, start != nil})
}

func panesOf(r Runner, window string) ([]string, error) {
	out, err := r.Run("list-panes", "-t", window, "-F", "#{pane_id}")
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, fmt.Errorf("window %s has no panes", window)
	}
	return strings.Split(out, "\n"), nil
}

func neighbour(panes []snapshot.Pane, i int, open []string) (string, bool) {
	for j := i - 1; j >= 0; j-- {
		if slices.Contains(open, panes[j].ID) {
			return panes[j].ID, false
		}
	}
	for j := i + 1; j < len(panes); j++ {
		if slices.Contains(open, panes[j].ID) {
			return panes[j].ID, true
		}
	}
	return open[len(open)-1], false
}

// build creates a window and its panes. It returns what to start in them and
// the pane to focus, and removes the window again if it fails part way.
func (b *builder) build(w snapshot.Window, first bool) ([]launch, string, error) {
	starts := make([][]string, len(w.Panes))
	for j, p := range w.Panes {
		starts[j] = b.o.Start(p, len(w.Panes) > 1)
	}
	panes, err := b.window(w, first, starts)
	var launches []launch
	focus := ""
	if err == nil {
		focus = panes[0]
		for j, p := range w.Panes {
			launches = append(launches, launch{panes[j], p.Program, starts[j] != nil})
			if p.Active {
				focus = panes[j]
			}
		}
		_, err = b.r.Run("select-pane", "-t", focus)
	}
	if err == nil && w.Zoomed && len(panes) > 1 {
		_, err = b.r.Run("resize-pane", "-Z", "-t", focus)
	}
	if err == nil && w.Link != "" {
		_, err = b.r.Run("set-option", "-w", "-t", focus, tmux.LinkOption, w.Link)
	}
	if err != nil {
		if !first && len(panes) > 0 {
			_, _ = b.r.Run("kill-window", "-t", panes[0])
		}
		return nil, "", err
	}
	return launches, focus, nil
}

// link puts a running window into the session at its saved index. A session
// can't start empty, so if the window is its first, the session starts with a
// placeholder window that this one then replaces.
func (b *builder) link(w snapshot.Window, source string, first bool) error {
	want := strconv.Itoa(w.Index)
	if !first {
		_, err := b.r.Run("link-window", "-d", "-s", source, "-t", b.target(want))
		return err
	}
	args := []string{"new-session", "-d", "-s", b.name}
	if x, y, ok := layoutSize(w.Layout); ok {
		args = append(args, "-x", x, "-y", y)
	}
	placeholder, err := b.r.Run(append(args, "-P", "-F", "#{window_index}")...)
	if err != nil {
		return err
	}
	b.created = true
	if err := b.mark(); err != nil {
		return err
	}
	if _, err := b.r.Run("link-window", "-d", "-k", "-s", source, "-t", b.target(want)); err != nil || placeholder == want {
		return err
	}
	_, err = b.r.Run("kill-window", "-t", b.target(placeholder))
	return err
}

func (b *builder) launchAll(launches []launch) error {
	agents := 0
	for _, l := range launches {
		if l.program.Kind == snapshot.Agent {
			if agents > 0 {
				time.Sleep(b.o.Pace)
			}
			agents++
		}
		if err := b.launch(l); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) target(index string) string {
	return "=" + b.name + ":" + index
}

func (b *builder) window(w snapshot.Window, first bool, starts [][]string) ([]string, error) {
	want := strconv.Itoa(w.Index)
	args := []string{"new-window", "-d", "-t", b.target(want)}
	if first {
		args = []string{"new-session", "-d", "-s", b.name}
		if x, y, ok := layoutSize(w.Layout); ok {
			args = append(args, "-x", x, "-y", y)
		}
	}
	if !w.AutoRename {
		args = append(args, "-n", w.Name)
	}
	args = append(args, "-c", b.dir(w.Panes[0].Cwd), "-P", "-F", "#{window_index}"+tmux.Sep+"#{pane_id}")
	out, err := b.r.Run(append(args, starts[0]...)...)
	if err != nil {
		return nil, err
	}
	b.created = b.created || first
	index, pane, ok := strings.Cut(out, tmux.Sep)
	if !ok {
		return nil, fmt.Errorf("unexpected tmux output %q", out)
	}
	panes := []string{pane}
	if first && index != want {
		if _, err := b.r.Run("move-window", "-s", b.target(index), "-t", b.target(want)); err != nil {
			return panes, err
		}
	}
	if first {
		if err := b.mark(); err != nil {
			return panes, err
		}
	}

	for j, p := range w.Panes[1:] {
		args := []string{"split-window", "-d", "-t", panes[len(panes)-1], "-c", b.dir(p.Cwd), "-P", "-F", "#{pane_id}"}
		id, err := b.r.Run(append(args, starts[j+1]...)...)
		if err != nil {
			return panes, err
		}
		panes = append(panes, id)
		if _, err := b.r.Run("select-layout", "-t", pane, "tiled"); err != nil {
			return panes, err
		}
	}
	if len(panes) > 1 && w.Layout != "" {
		if _, err := b.r.Run("select-layout", "-t", pane, w.Layout); err != nil {
			b.o.Warnf("window %d (%s): kept a tiled layout: %v", w.Index, w.Name, err)
		}
	}
	if len(panes) > 1 {
		return panes, b.ready(panes)
	}
	return panes, nil
}

// mark sets the options by which a rebuilt session is known later as the
// saved one.
func (b *builder) mark() error {
	for _, o := range [][2]string{{tmux.OriginOption, b.origin}, {tmux.GroupOption, b.group}} {
		if o[1] == "" {
			continue
		}
		if _, err := b.r.Run("set-option", "-t", b.target(""), o[0], o[1]); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) ready(panes []string) error {
	for _, p := range panes {
		if _, err := b.r.Run("set-option", "-p", "-t", p, tmux.ReadyOption, "1"); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) dir(path string) string {
	if path != "" && b.o.DirExists(path) {
		return path
	}
	if path != "" {
		b.o.Warnf("%s no longer exists, using %s", path, b.o.Home)
	}
	return b.o.Home
}

func (b *builder) launch(l launch) error {
	command, run := b.command(l.program)
	if command == "" {
		return nil
	}
	if strings.ContainsFunc(command, unicode.IsControl) {
		b.o.Warnf("not typing %q: it contains control characters", command)
		return nil
	}
	b.waitForPrompt(l)
	if _, err := b.r.Run("send-keys", "-t", l.pane, "-l", "--", command); err != nil {
		return err
	}
	if !run {
		return nil
	}
	_, err := b.r.Run("send-keys", "-t", l.pane, "Enter")
	return err
}

// waitForPrompt holds off typing until the pane's shell has drawn something,
// otherwise the terminal echoes the keys and the shell then prints them again.
// Below saved output, that is once the output is shown and the cursor has
// moved off the start of the line.
func (b *builder) waitForPrompt(l launch) {
	for deadline := time.Now().Add(b.o.PromptWait); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		out, err := b.r.Run("display-message", "-p", "-t", l.pane, "#{cursor_x},#{cursor_y},#{"+tmux.ShownOption+"}")
		if err != nil || out == "" {
			return
		}
		drawn := !strings.HasPrefix(out, "0,0,")
		prompt := !strings.HasPrefix(out, "0,") && strings.HasSuffix(out, ",1")
		if !l.shown && drawn || l.shown && prompt {
			return
		}
	}
}

// command returns what to type into a pane, and whether to run it.
func (b *builder) command(p snapshot.Program) (string, bool) {
	var args []string
	run := true
	switch p.Kind {
	case snapshot.Agent:
		var s snapshot.AgentSession
		if p.Agent != nil {
			s = *p.Agent
		}
		a := agent.Lookup(b.o.Agents, s.Tool)
		if a == nil {
			b.o.Warnf("tmuxresume doesn't know how to resume %q, leaving a shell", s.Tool)
			return "", false
		}
		var note string
		if args, note = a.Resume(s); note != "" {
			b.o.Warnf("%s", note)
		}
	case snapshot.Command:
		args = p.Command
		run = Restartable(args) || b.o.Runs(shell.Join(args))
	default:
		return "", false
	}
	typed, ok := shell.For(b.shell(), args)
	if !ok {
		b.o.Warnf("not typing %s: it can't be quoted safely for %s", shell.Join(args), b.shell())
		return "", false
	}
	return typed, run
}

func layoutSize(layout string) (string, string, bool) {
	if strings.HasPrefix(layout, "{") {
		var l struct {
			L struct{ W, H int }
		}
		if json.Unmarshal([]byte(layout), &l) != nil || l.L.W <= 0 || l.L.H <= 0 {
			return "", "", false
		}
		return strconv.Itoa(l.L.W), strconv.Itoa(l.L.H), true
	}
	_, rest, _ := strings.Cut(layout, ",")
	dims, _, _ := strings.Cut(rest, ",")
	x, y, ok := strings.Cut(dims, "x")
	w, errW := strconv.Atoi(x)
	h, errH := strconv.Atoi(y)
	if !ok || errW != nil || errH != nil || w <= 0 || h <= 0 {
		return "", "", false
	}
	return x, y, true
}
