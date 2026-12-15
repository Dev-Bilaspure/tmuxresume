package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
)

const asTmuxresume = "TMUXRESUME_TEST_AS_BINARY"

// TestMain lets the test binary stand in for tmuxresume in tmux panes.
func TestMain(m *testing.M) {
	if os.Getenv(asTmuxresume) != "" {
		os.Exit(Execute("test"))
	}
	os.Exit(m.Run())
}

func TestRestoredPanesStartAtTheirFinalSize(t *testing.T) {
	version, err := exec.Command("tmux", "-V").Output()
	if err != nil {
		t.Skip("tmux not installed")
	}
	if strings.HasPrefix(string(version), "tmux 3.0") {
		t.Skip("tmux 3.0 doesn't always pass a pane's final size on to it")
	}
	state, sizes := t.TempDir(), t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	sock := fmt.Sprintf("tmuxresume-size-%d-%d", os.Getpid(), time.Now().UnixNano())
	tmux := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("tmux", append([]string{"-L", sock}, args...)...)
		cmd.Env = append(os.Environ(), "SHELL=/bin/sh", asTmuxresume+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "src", "-x", "160", "-y", "40")
	t.Cleanup(func() { stopTmux(sock, state) })
	tmux("set-option", "-g", "default-command", `stty size >"`+sizes+`/$TMUX_PANE"; exec /bin/sh`)
	tmux("split-window", "-h", "-t", "=src:0")
	tmux("split-window", "-v", "-t", "=src:0.1")
	tmux("resize-pane", "-t", "=src:0.0", "-x", "20")

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"save"}, {"resume", "src", "--as", "dst", "-d"}} {
		var out bytes.Buffer
		a := &app{self: self, in: strings.NewReader(""), out: &out, errOut: &out}
		root := newRoot(a, "test")
		root.SetArgs(append([]string{"-L", sock}, args...))
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
	}

	panes := strings.Split(tmux("list-panes", "-t", "=dst:0", "-F", "#{pane_id} #{pane_height} #{pane_width}"), "\n")
	if len(panes) != 3 {
		t.Fatalf("restored panes = %q", panes)
	}
	for _, p := range panes {
		id, size, _ := strings.Cut(p, " ")
		var got []byte
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if got, err = os.ReadFile(filepath.Join(sizes, id)); err == nil && len(got) > 0 {
				break
			}
		}
		if strings.TrimSpace(string(got)) != size {
			t.Errorf("pane %s started at %q, but its size is %s", id, strings.TrimSpace(string(got)), size)
		}
	}
}

// stopTmux kills a test's tmux server and waits for the watcher that resume
// started there to let go of the state directory, so the test can remove it.
func stopTmux(sock, state string) {
	_ = exec.Command("tmux", "-L", sock, "kill-server").Run()
	watcher := store.Store{Dir: filepath.Join(state, sock)}
	for deadline := time.Now().Add(5 * time.Second); watcher.WatcherRunning() && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
}
