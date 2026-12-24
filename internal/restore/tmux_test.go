package restore

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/capture"
	"github.com/Dev-Bilaspure/tmuxresume/internal/proc"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

const fakeClaude = "TMUXRESUME_FAKE_CLAUDE"

// TestMain lets the test binary stand in for a running Claude Code.
func TestMain(m *testing.M) {
	if os.Getenv(fakeClaude) != "" {
		time.Sleep(time.Hour)
		return
	}
	os.Exit(m.Run())
}

func startServer(t *testing.T) tmux.Client {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	c := tmux.Client{Name: fmt.Sprintf("tmuxresume-test-%d-%s", os.Getpid(), t.Name())}
	cmd := exec.Command("tmux", c.Args("-f", "/dev/null", "new-session", "-d", "-s", "boot")...)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("start tmux: %v: %s", err, out)
	}
	t.Cleanup(func() {
		_, _ = c.Run("kill-server")
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if _, err := c.Run("list-sessions"); errors.Is(err, tmux.ErrNoServer) {
				return
			}
		}
	})
	return c
}

func dir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func snapshotOf(t *testing.T, c tmux.Client, name string, agents []agent.Agent) snapshot.Snapshot {
	t.Helper()
	panes, err := c.Panes()
	if err != nil {
		t.Fatal(err)
	}
	procs, err := proc.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range (capture.Capturer{Procs: procs, Agents: agents}).Sessions(panes) {
		if s.Snapshot.Session == name {
			return s.Snapshot
		}
	}
	t.Fatalf("session %s not found", name)
	return snapshot.Snapshot{}
}

func TestRoundTrip(t *testing.T) {
	c := startServer(t)
	a, b, d := dir(t), dir(t), dir(t)
	logs := filepath.Join(dir(t), "café logs")
	if err := os.Mkdir(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := c.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	run("new-session", "-d", "-s", "src", "-x", "160", "-y", "40", "-n", "code", "-c", a)
	run("split-window", "-h", "-t", "=src:0", "-c", b)
	run("split-window", "-v", "-t", "=src:0.1", "-c", d)
	run("new-window", "-t", "=src:3", "-n", "lögs", "-c", logs, "sleep 300")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir(t), "claude")
	if err := os.Symlink(self, fake); err != nil {
		t.Fatal(err)
	}
	run("new-window", "-t", "=src:5", "-n", "agent", "-c", a, "exec env "+fakeClaude+"=1 "+fake+" --model opus")
	agentPID, err := strconv.Atoi(run("display-message", "-p", "-t", "=src:5", "#{pane_pid}"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() (bool, string) {
		procs, err := proc.Load()
		if err != nil {
			return false, err.Error()
		}
		args := procs.Args(agentPID)
		return len(args) > 0 && filepath.Base(args[0]) == "claude", strings.Join(args, " ")
	})
	run("select-window", "-t", "=src:3")

	claudes := claudeDir(t, true)
	write(t, filepath.Join(claudes, "sessions", "s.json"), fmt.Sprintf(`{"pid":%d,"sessionId":%q,"name":"auth-service","cwd":%q}`, agentPID, id, a))
	agents := []agent.Agent{agent.LoadClaude(claudes)}
	src := snapshotOf(t, c, "src", agents)

	if err := Restore(c, src, Options{Name: "dst", Agents: agents}); err != nil {
		t.Fatal(err)
	}
	dst := snapshotOf(t, c, "dst", nil)

	if len(dst.Windows) != 3 {
		t.Fatalf("restored %d windows, want 3", len(dst.Windows))
	}
	for i, w := range dst.Windows {
		want := src.Windows[i]
		if w.Index != want.Index || w.Name != want.Name || w.Active != want.Active || len(w.Panes) != len(want.Panes) {
			t.Errorf("window %d = %+v, want %+v", i, w, want)
		}
		for j, p := range w.Panes {
			if p.Cwd != want.Panes[j].Cwd {
				t.Errorf("window %d pane %d cwd = %s, want %s", w.Index, j, p.Cwd, want.Panes[j].Cwd)
			}
		}
	}
	if src.Origin == "" || dst.Origin != src.Origin {
		t.Errorf("origin = %q, want %q", dst.Origin, src.Origin)
	}
	if geometry(dst.Windows[0].Layout) != geometry(src.Windows[0].Layout) {
		t.Errorf("layout = %s, want %s", dst.Windows[0].Layout, src.Windows[0].Layout)
	}

	waitFor(t, func() (bool, string) {
		logs, resumed := run("capture-pane", "-p", "-t", "=dst:3"), run("capture-pane", "-p", "-t", "=dst:5")
		ok := strings.Contains(logs, "sleep 300") && strings.Contains(resumed, "claude --resume "+id)
		return ok, fmt.Sprintf("programs: %+v / %+v\nwindow 3:\n%s\nwindow 5:\n%s", src.Windows[1].Panes[0].Program, src.Windows[2].Panes[0].Program, logs, resumed)
	})
}

func TestGroupRoundTrip(t *testing.T) {
	c := startServer(t)
	work := dir(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := c.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run("new-session", "-d", "-s", "main", "-n", "code", "-c", work)
	run("new-window", "-t", "=main:1", "-n", "logs", "-c", work, "sleep 300")
	run("new-session", "-d", "-t", "=main", "-s", "side")
	run("select-window", "-t", "=main:0")
	run("select-window", "-t", "=side:1")
	waitFor(t, func() (bool, string) {
		p := snapshotOf(t, c, "main", nil).Windows[1].Panes[0].Program
		return p.Kind == snapshot.Command, fmt.Sprintf("%+v", p)
	})
	main, side := snapshotOf(t, c, "main", nil), snapshotOf(t, c, "side", nil)
	if main.Group == "" || side.Group != main.Group {
		t.Fatalf("groups = %q and %q", main.Group, side.Group)
	}
	run("kill-session", "-t", "=main")
	run("kill-session", "-t", "=side")

	if err := Restore(c, main, Options{}); err != nil {
		t.Fatal(err)
	}
	if err := Join(c, side, "main", Options{}); err != nil {
		t.Fatal(err)
	}
	windows := func(session string) string {
		return run("list-windows", "-t", "="+session, "-F", "#{window_id} #{window_name} #{window_active}")
	}
	mainWindows, sideWindows := strings.Split(windows("main"), "\n"), strings.Split(windows("side"), "\n")
	if len(mainWindows) != 2 || len(sideWindows) != 2 {
		t.Fatalf("main has %q, side has %q", mainWindows, sideWindows)
	}
	for i := range mainWindows {
		mainID, _, _ := strings.Cut(mainWindows[i], " ")
		sideID, _, _ := strings.Cut(sideWindows[i], " ")
		if mainID != sideID {
			t.Errorf("main and side don't share their windows: %q, %q", mainWindows, sideWindows)
		}
	}
	if !strings.HasSuffix(mainWindows[0], " 1") || !strings.HasSuffix(sideWindows[1], " 1") {
		t.Errorf("current windows: main %q, side %q", mainWindows, sideWindows)
	}
	panes := strings.Fields(run("list-panes", "-a", "-F", "#{pane_id}"))
	slices.Sort(panes)
	if panes = slices.Compact(panes); len(panes) != 3 {
		t.Errorf("panes %q are running, want the boot session's and two", panes)
	}
	waitFor(t, func() (bool, string) {
		logs := run("capture-pane", "-p", "-J", "-t", "=main:1")
		return strings.Count(logs, "sleep 300") == 1, logs
	})
	if got := snapshotOf(t, c, "side", nil); got.Group != main.Group || got.Origin != side.Origin {
		t.Errorf("rebuilt side is in %q from %q, want %q from %q", got.Group, got.Origin, main.Group, side.Origin)
	}
}

func TestLinkRoundTrip(t *testing.T) {
	c := startServer(t)
	work := dir(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := c.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run("new-session", "-d", "-s", "main", "-x", "160", "-y", "40", "-n", "code", "-c", work)
	run("split-window", "-h", "-t", "=main:0", "-c", work)
	run("new-window", "-t", "=main:1", "-n", "logs", "-c", work, "sleep 300")
	run("new-session", "-d", "-s", "solo", "-c", work)
	run("link-window", "-s", "=main:1", "-t", "=solo:3")
	run("link-window", "-s", "=main:0", "-t", "=solo:5")
	run("kill-window", "-t", "=solo:0")
	run("select-window", "-t", "=solo:5")
	waitFor(t, func() (bool, string) {
		p := snapshotOf(t, c, "main", nil).Windows[1].Panes[0].Program
		return p.Kind == snapshot.Command, fmt.Sprintf("%+v", p)
	})
	main, solo := snapshotOf(t, c, "main", nil), snapshotOf(t, c, "solo", nil)
	if l := main.Windows[1].Link; l == "" || solo.Windows[0].Link != l || solo.Windows[1].Link != main.Windows[0].Link {
		t.Fatalf("links: main %+v, solo %+v", main.Windows, solo.Windows)
	}
	run("kill-session", "-t", "=main")
	run("kill-session", "-t", "=solo")

	if err := Restore(c, main, Options{}); err != nil {
		t.Fatal(err)
	}
	panes, err := c.Panes()
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]string{}
	for _, p := range panes {
		links[p.Link] = p.WindowID
	}
	if err := Restore(c, solo, Options{Links: links}); err != nil {
		t.Fatal(err)
	}

	windows := func(session string) string {
		return run("list-windows", "-t", "="+session, "-F", "#{window_index} #{window_id} #{window_active}")
	}
	mainWindows, soloWindows := strings.Split(windows("main"), "\n"), strings.Split(windows("solo"), "\n")
	id := func(w string) string { return strings.Fields(w)[1] }
	if len(mainWindows) != 2 || len(soloWindows) != 2 {
		t.Fatalf("main has %q, solo has %q", mainWindows, soloWindows)
	}
	if id(soloWindows[0]) != id(mainWindows[1]) || id(soloWindows[1]) != id(mainWindows[0]) {
		t.Errorf("solo's windows %q aren't main's %q", soloWindows, mainWindows)
	}
	if !strings.HasPrefix(soloWindows[0], "3 ") || soloWindows[1] != "5 "+id(mainWindows[0])+" 1" {
		t.Errorf("solo's windows = %q, want 3 and 5, with 5 current", soloWindows)
	}
	all := strings.Fields(run("list-panes", "-a", "-F", "#{pane_id}"))
	slices.Sort(all)
	if all = slices.Compact(all); len(all) != 4 {
		t.Errorf("panes %q are running, want the boot session's and three", all)
	}
	waitFor(t, func() (bool, string) {
		logs := run("capture-pane", "-p", "-J", "-t", "=main:1")
		return strings.Count(logs, "sleep 300") == 1, logs
	})
	again := snapshotOf(t, c, "solo", nil)
	if geometry(again.Windows[1].Layout) != geometry(main.Windows[0].Layout) {
		t.Errorf("layout = %s, want %s", again.Windows[1].Layout, main.Windows[0].Layout)
	}
	if again.Windows[0].Link != main.Windows[1].Link || again.Windows[1].Link != main.Windows[0].Link {
		t.Errorf("links after the restore: %+v, want main's %+v", again.Windows, main.Windows)
	}
}

var (
	paneIDs     = regexp.MustCompile(`(\d+x\d+,\d+,\d+),\d+`)
	jsonPaneIDs = regexp.MustCompile(`,"I":"%\d+"`)
)

func geometry(layout string) string {
	if strings.HasPrefix(layout, "{") {
		return jsonPaneIDs.ReplaceAllString(layout, "")
	}
	_, cells, _ := strings.Cut(layout, ",")
	return paneIDs.ReplaceAllString(cells, "$1")
}

func waitFor(t *testing.T, check func() (bool, string)) {
	t.Helper()
	var state string
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var ok bool
		if ok, state = check(); ok {
			return
		}
	}
	t.Errorf("condition not met in time; last state:\n%s", state)
}

func TestReopenInTmux(t *testing.T) {
	c := startServer(t)
	a, b, d := dir(t), dir(t), dir(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := c.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run("new-session", "-d", "-s", "src", "-x", "160", "-y", "40", "-n", "code", "-c", a)
	run("split-window", "-h", "-t", "=src:0", "-c", b)
	run("split-window", "-v", "-t", "=src:0.0", "-c", d)
	run("new-window", "-t", "=src:3", "-n", "logs", "-c", b, "sleep 300")
	run("split-window", "-t", "=src:3", "-c", d)
	settled := func() snapshot.Snapshot {
		t.Helper()
		var s snapshot.Snapshot
		waitFor(t, func() (bool, string) {
			s = snapshotOf(t, c, "src", nil)
			return len(s.Windows) == 2 && s.Windows[0].Panes[1].Cwd == d && s.Windows[1].Panes[1].Cwd == d, fmt.Sprintf("%+v", s)
		})
		return s
	}
	saved := settled()
	code, logs := saved.Windows[0], saved.Windows[1]

	run("kill-window", "-t", "=src:3")
	run("kill-pane", "-t", code.Panes[1].ID)
	o := Options{Agents: []agent.Agent{}, PromptWait: time.Second}

	pane, err := ReopenPane(c, code, 1, o)
	if err != nil {
		t.Fatal(err)
	}
	focus, err := ReopenWindow(c, "src", logs, o)
	if err != nil {
		t.Fatal(err)
	}

	now := settled()
	if len(now.Windows) != 2 {
		t.Fatalf("got %d windows, want 2", len(now.Windows))
	}
	w := now.Windows[0]
	if w.Panes[1].ID != pane || w.Panes[1].Cwd != d || geometry(w.Layout) != geometry(code.Layout) {
		t.Errorf("pane came back as %+v in %s, want %s in %s", w.Panes[1], w.Layout, d, code.Layout)
	}
	w = now.Windows[1]
	if w.Index != 3 || w.Name != "logs" || len(w.Panes) != 2 || w.Panes[1].Cwd != d || geometry(w.Layout) != geometry(logs.Layout) {
		t.Errorf("window came back as %+v, want %+v", w, logs)
	}
	if !slices.ContainsFunc(w.Panes, func(p snapshot.Pane) bool { return p.ID == focus }) {
		t.Errorf("focus %s is not in the reopened window", focus)
	}
	waitFor(t, func() (bool, string) {
		out := run("capture-pane", "-p", "-t", w.Panes[0].ID)
		return strings.Contains(out, "sleep 300"), out
	})

	run("new-window", "-t", "=src:4")
	run("kill-window", "-t", "=src:3")
	if _, err := ReopenWindow(c, "src", logs, o); err != nil {
		t.Fatal(err)
	}
	if out := run("list-windows", "-t", "=src", "-F", "#{window_index}:#{window_name}"); !strings.Contains(out, "3:logs") {
		t.Errorf("windows = %s", out)
	}
	run("kill-window", "-t", "=src:3")
	run("new-window", "-t", "=src:3")
	if _, err := ReopenWindow(c, "src", logs, o); err != nil {
		t.Fatal(err)
	}
	if out := run("list-windows", "-t", "=src", "-F", "#{window_index}:#{window_name}"); !strings.Contains(out, "5:logs") {
		t.Errorf("windows = %s", out)
	}
}

func TestRestoreShowsSavedOutputInTmux(t *testing.T) {
	c := startServer(t)
	work := dir(t)
	saved := filepath.Join(dir(t), "output")
	write(t, saved, "\x1b[32mPASS\x1b[0m old test run\nFAIL auth_test.go:42\n\x1b[0m")
	s := snapshot.Snapshot{Session: "back", Windows: []snapshot.Window{{Index: 0, Name: "dev", Panes: []snapshot.Pane{
		{ID: "%1", Cwd: work, Program: snapshot.Program{Kind: snapshot.Command, Command: []string{"make", "watch"}}},
		{ID: "%2", Cwd: work, Program: snapshot.Program{Kind: snapshot.Shell}},
	}}}}
	start := func(p snapshot.Pane, _ bool) []string {
		if p.ID != "%1" {
			return nil
		}
		script := `cat "$1"; tmux set-option -p -t "$TMUX_PANE" ` + tmux.ShownOption + ` 1; exec /bin/sh`
		return []string{"/bin/sh", "-c", script, "sh", saved}
	}
	if err := Restore(c, s, Options{Agents: []agent.Agent{}, Start: start, PromptWait: 3 * time.Second}); err != nil {
		t.Fatal(err)
	}
	var screen string
	waitFor(t, func() (bool, string) {
		screen, _ = c.Run("capture-pane", "-p", "-t", "=back:0.0")
		return strings.Contains(screen, "make watch"), screen
	})
	if strings.Count(screen, "make watch") != 1 || !strings.Contains(screen, "PASS old test run\nFAIL auth_test.go:42\n") {
		t.Errorf("pane shows:\n%s", screen)
	}
	if strings.Index(screen, "FAIL") > strings.Index(screen, "make watch") {
		t.Errorf("command typed above the saved output:\n%s", screen)
	}
	if out, _ := c.Run("capture-pane", "-p", "-t", "=back:0.1"); strings.Contains(out, "PASS") {
		t.Errorf("output shown in the wrong pane:\n%s", out)
	}
	if cwd, _ := c.Run("display-message", "-p", "-t", "=back:0.0", "#{pane_current_path}"); cwd != work {
		t.Errorf("pane is in %s, want %s", cwd, work)
	}
}

func TestRestoreTypesACommandStartingWithADash(t *testing.T) {
	c := startServer(t)
	s := snapshot.Snapshot{Session: "dash", Windows: []snapshot.Window{{Index: 0, Name: "w", Panes: []snapshot.Pane{
		{Cwd: dir(t), Program: snapshot.Program{Kind: snapshot.Command, Command: []string{"-sh", "--login"}}},
	}}}}
	if err := Restore(c, s, Options{Agents: []agent.Agent{}, PromptWait: 3 * time.Second}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() (bool, string) {
		out, _ := c.Run("capture-pane", "-p", "-J", "-t", "=dash:0")
		return strings.Contains(out, "-sh --login"), out
	})
}
