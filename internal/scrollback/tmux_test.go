package scrollback

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/capture"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

func TestReadInTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	c := tmux.Client{Name: fmt.Sprintf("tmuxresume-scrollback-%d", os.Getpid())}
	cmd := exec.Command("tmux", c.Args("-f", "/dev/null", "new-session", "-d", "-s", "out", "-x", "40", "-y", "10")...)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh", "PS1=$ ")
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
	run := func(args ...string) string {
		t.Helper()
		out, err := c.Run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	settle := func(want string) tmux.Pane {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if strings.Contains(run("capture-pane", "-p", "-J", "-t", "=out:", "-S", "-"), want) {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
		panes, err := c.Panes()
		if err != nil {
			t.Fatal(err)
		}
		return panes[0]
	}
	store := fakeStore{}
	r := &Recorder{Lines: 50, Tmux: c, Store: store, Logf: t.Logf}
	record := func(p tmux.Pane) string {
		t.Helper()
		s := capture.Session{Panes: []tmux.Pane{p}, Snapshot: snapshot.Snapshot{Session: "out", Instance: "i", Windows: []snapshot.Window{{Panes: []snapshot.Pane{{ID: p.PaneID}}}}}}
		r.last = nil
		r.Record(s, time.Now())
		return store["out i "+p.PaneID]
	}

	run("send-keys", "-t", "=out:", `seq 1 80; printf '\033[31mred\033[0m café …\n'; printf '%060d\n' 7; echo done`, "Enter")
	got := record(settle("\ndone"))
	lines := strings.Split(strings.TrimSuffix(got, "\x1b[0m"), "\n")
	if !strings.Contains(got, "\x1b[31mred") || !strings.Contains(got, "café …") {
		t.Errorf("colours or text lost:\n%q", got)
	}
	if lines[0] != "34" {
		t.Errorf("first line kept is %q, want the 50th from the end", lines[0])
	}
	if !strings.Contains(got, strings.Repeat("0", 59)+"7\n") {
		t.Errorf("wrapped line not joined:\n%s", got)
	}
	if last := lines[len(lines)-2]; last != "done" {
		t.Errorf("last line %q; the prompt below the output should be left out", last)
	}
	if n := len(lines) - 1; n != 50 {
		t.Errorf("kept %d lines, want 50", n)
	}

	run("send-keys", "-t", "=out:", "PS1='a-long-prompt-that-wraps-over-two-rows-of-this-pane $ '; echo wrapped", "Enter")
	got = record(settle("\nwrapped"))
	if !strings.HasSuffix(got, "\nwrapped\n\x1b[0m") {
		t.Errorf("a prompt wrapping over two rows was kept:\n%q", got[max(len(got)-120, 0):])
	}

	run("new-window", "-d", "-t", "=out:5", "sh -c 'echo compiling; echo ready on :3000; sleep 100'")
	var server tmux.Pane
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		panes, _ := c.Panes()
		for _, p := range panes {
			if p.WindowIndex == 5 {
				server = p
			}
		}
		if server.CursorY == 2 {
			break
		}
	}
	if got := record(server); got != "compiling\nready on :3000\n" {
		t.Errorf("a program's last line was lost: %q", got)
	}

	run("new-window", "-d", "-t", "=out:6", "seq 900 990 | less")
	var pager tmux.Pane
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline) && !pager.Alternate; time.Sleep(50 * time.Millisecond) {
		panes, _ := c.Panes()
		for _, p := range panes {
			if p.WindowIndex == 6 {
				pager = p
			}
		}
	}
	if got := record(pager); strings.Contains(got, "900") {
		t.Errorf("the first line of less was saved: %q", got)
	}

	run("send-keys", "-t", "=out:", "echo ready; seq 500 600 | less", "Enter")
	p := settle("ready")
	for i := 0; !p.Alternate && i < 20; i++ {
		time.Sleep(100 * time.Millisecond)
		panes, _ := c.Panes()
		p = panes[0]
	}
	if !p.Alternate {
		t.Fatal("less did not switch to the alternate screen")
	}
	got = record(p)
	if strings.Contains(got, "555") || !strings.Contains(got, "done\n") || !strings.HasSuffix(got, "| less\nready\n\x1b[0m") {
		t.Errorf("kept the full-screen program instead of the shell behind it:\n%s", got)
	}
}
