package restore

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

func startServer(t *testing.T) tmux.Client {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	c := tmux.Client{Name: fmt.Sprintf("tmuxresume-test-%d", os.Getpid())}
	cmd := exec.Command("tmux", c.Args("-f", "/dev/null", "new-session", "-d", "-s", "boot")...)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("start tmux: %v: %s", err, out)
	}
	t.Cleanup(func() { _, _ = c.Run("kill-server") })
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
	a, b := dir(t), dir(t)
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
	run("new-window", "-t", "=src:3", "-n", "lögs", "-c", logs, "sleep 300")
	run("new-window", "-t", "=src:5", "-n", "agent", "-c", a, "sleep 301")
	agentPID, err := strconv.Atoi(run("display-message", "-p", "-t", "=src:5", "#{pane_pid}"))
	if err != nil {
		t.Fatal(err)
	}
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
