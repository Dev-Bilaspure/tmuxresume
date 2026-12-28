package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
)

func TestSocketsSharingAName(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))

	dir := socketDir(t)
	a, b := filepath.Join(dir, "a", "pair"), filepath.Join(dir, "b", "pair")
	old := snapshot.Snapshot{Version: snapshot.Version, Session: "older", Windows: []snapshot.Window{{Name: "w", Panes: []snapshot.Pane{{Cwd: "/"}}}}}
	if err := (store.Store{Dir: filepath.Join(state, "pair")}).Save(old, 5); err != nil {
		t.Fatal(err)
	}
	for socket, session := range map[string]string{a: "alpha", b: "beta"} {
		if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
			t.Fatal(err)
		}
		start := exec.Command("tmux", "-S", socket, "-f", "/dev/null", "new-session", "-d", "-s", session)
		start.Env = append(os.Environ(), "SHELL=/bin/sh")
		if out, err := start.CombinedOutput(); err != nil {
			t.Fatalf("start tmux: %v: %s", err, out)
		}
		t.Cleanup(func() { _ = exec.Command("tmux", "-S", socket, "kill-server").Run() })
	}
	run := func(socket string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		a := &app{out: &out, errOut: &out}
		root := newRoot(a, "test")
		root.SetArgs(append([]string{"-S", socket}, args...))
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}

	run(a, "save")
	run(b, "save")
	if ls := run(a, "ls"); !strings.Contains(ls, "alpha") || !strings.Contains(ls, "older") || strings.Contains(ls, "beta") {
		t.Errorf("ls on a:\n%s", ls)
	}
	if ls := run(b, "ls"); !strings.Contains(ls, "beta") || strings.Contains(ls, "alpha") || strings.Contains(ls, "older") {
		t.Errorf("ls on b:\n%s", ls)
	}
	if _, err := os.Stat(filepath.Join(state, "pair")); !os.IsNotExist(err) {
		t.Errorf("the old directory is still there: %v", err)
	}
}
