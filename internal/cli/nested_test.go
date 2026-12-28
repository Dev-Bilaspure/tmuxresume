package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/proc"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
)

func TestNestedTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))

	outer := fmt.Sprintf("tmuxresume-outer-%d", os.Getpid())
	inner := fmt.Sprintf("tmuxresume-inner-%d", os.Getpid())
	fore := fmt.Sprintf("tmuxresume-fore-%d", os.Getpid())
	far := filepath.Join(socketDir(t), "far")
	servers := [][]string{{"-L", outer}, {"-L", inner}, {"-L", fore}, {"-S", far}}
	kill := func() {
		for _, s := range servers {
			_ = exec.Command("tmux", append(s, "kill-server")...).Run()
		}
	}
	t.Cleanup(kill)
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", outer, "-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	work, _ := filepath.EvalSymlinks(t.TempDir())

	tmux("new-session", "-d", "-s", "top", "-n", "nest", "-c", work, "-x", "120", "-y", "40")
	if out, err := exec.Command("tmux", "-S", far, "-f", "/dev/null", "new-session", "-d", "-s", "far").CombinedOutput(); err != nil {
		t.Fatalf("start the far server: %v: %s", err, out)
	}
	want := map[string][]string{
		"nest": {"tmux", "-L", inner, "-f", "/dev/null", "new-session", "-s", "deep"},
		"far":  {"tmux", "-S", far, "attach", "-t", "far"},
	}
	typed := map[string]string{
		"nest": shell.Join(want["nest"]),
		"far":  "TMUX=" + far + " tmux attach -t far",
	}
	if !environments(t) {
		want["far"] = []string{"tmux", "attach", "-t", "far"}
	}
	if exec.Command("tmux", "-D", "-V").Run() == nil {
		want["fore"] = []string{"tmux", "-L", fore, "-f", "/dev/null", "-D"}
		typed["fore"] = shell.Join(want["fore"])
	}
	for name, line := range typed {
		if name != "nest" {
			tmux("new-window", "-d", "-t", "=top:", "-n", name, "-c", work)
		}
		tmux("send-keys", "-t", "=top:"+name, line, "Enter")
	}
	waitFor(t, "the inner tmux to start", func() bool {
		return strings.Count(tmux("list-panes", "-s", "-t", "=top", "-F", "#{pane_current_command}"), "tmux") == len(typed)
	})

	var out bytes.Buffer
	a := &app{out: &out, errOut: &out}
	root := newRoot(a, "test")
	root.SetArgs([]string{"-L", outer, "save", "top"})
	if err := root.Execute(); err != nil {
		t.Fatalf("save: %v\n%s", err, out.String())
	}
	snap, err := store.Store{Dir: filepath.Join(state, outer)}.Load("top")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range snap.Windows {
		if got := w.Panes[0].Program.Command; !slices.Equal(got, want[w.Name]) {
			t.Errorf("%s saved as %q, want %q", w.Name, got, want[w.Name])
		}
	}

	kill()
	time.Sleep(200 * time.Millisecond)
	root = newRoot(a, "test")
	root.SetArgs([]string{"-L", outer, "resume", "top", "--detached"})
	if err := root.Execute(); err != nil {
		t.Fatalf("resume: %v\n%s", err, out.String())
	}
	for name, command := range want {
		line := shell.Join(command)
		waitFor(t, line+" to be typed in "+name, func() bool {
			return strings.Contains(tmux("capture-pane", "-p", "-J", "-t", "=top:"+name), line)
		})
		if got := tmux("display-message", "-p", "-t", "=top:"+name, "#{pane_current_command}"); got == "tmux" {
			t.Errorf("%s runs %s, want the command typed but not run", name, got)
		}
	}
	for _, s := range servers[1:] {
		if exec.Command("tmux", append(s, "list-sessions")...).Run() == nil {
			t.Errorf("restoring the outer server started tmux %v", s)
		}
	}
}

// environments reports whether this system shows other processes'
// environment, which macOS often hides.
func environments(t *testing.T) bool {
	t.Helper()
	cmd := exec.Command("sleep", "30")
	cmd.Env = []string{"SEEN=1"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	procs, err := proc.Load()
	if err != nil {
		t.Fatal(err)
	}
	_, ok := procs.Getenv(cmd.Process.Pid, "SEEN")
	return ok
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
