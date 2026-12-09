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

	"github.com/Dev-Bilaspure/tmuxresume/internal/capture"
	"github.com/Dev-Bilaspure/tmuxresume/internal/claude"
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

func snapshotOf(t *testing.T, c tmux.Client, name string, sessions map[int]claude.Session) snapshot.Snapshot {
	t.Helper()
	panes, err := c.Panes()
	if err != nil {
		t.Fatal(err)
	}
	procs, err := proc.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range (capture.Capturer{Procs: procs, Claude: sessions}).Sessions(panes) {
		if s.Snapshot.Session == name {
			return s.Snapshot
		}
	}
	t.Fatalf("session %s not found", name)
	return snapshot.Snapshot{}
}

func TestRoundTrip(t *testing.T) {
	c := startServer(t)
	a, b, logs := dir(t), dir(t), dir(t)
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
	run("new-window", "-t", "=src:3", "-n", "logs", "-c", logs, "sleep 300")
	run("new-window", "-t", "=src:5", "-n", "agent", "-c", a, "sleep 301")
	agentPID, err := strconv.Atoi(run("display-message", "-p", "-t", "=src:5", "#{pane_pid}"))
	if err != nil {
		t.Fatal(err)
	}
	run("select-window", "-t", "=src:3")

	sessions := map[int]claude.Session{agentPID: {PID: agentPID, ID: id, Name: "auth-service", Cwd: a}}
	src := snapshotOf(t, c, "src", sessions)

	if err := Restore(c, src, Options{Name: "dst"}); err != nil {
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
	if geometry(dst.Windows[0].Layout) != geometry(src.Windows[0].Layout) {
		t.Errorf("layout = %s, want %s", dst.Windows[0].Layout, src.Windows[0].Layout)
	}

	waitFor(t, func() bool {
		return strings.Contains(run("capture-pane", "-p", "-t", "=dst:3"), "sleep 300") &&
			strings.Contains(run("capture-pane", "-p", "-t", "=dst:5"), "claude --resume "+id)
	})
}

var paneIDs = regexp.MustCompile(`(\d+x\d+,\d+,\d+),\d+`)

func geometry(layout string) string {
	_, cells, _ := strings.Cut(layout, ",")
	return paneIDs.ReplaceAllString(cells, "$1")
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Error("condition not met in time")
}
