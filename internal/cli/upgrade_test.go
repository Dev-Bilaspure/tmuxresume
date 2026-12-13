package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

func TestBinaryFor(t *testing.T) {
	bin := t.TempDir()
	writeScript(t, filepath.Join(bin, "tmuxresume"), "exit 0")
	t.Setenv("PATH", bin)
	if got := binaryFor("tmuxresume"); got != filepath.Join(bin, "tmuxresume") {
		t.Errorf("by name: %q", got)
	}
	if got := binaryFor("/opt/tmuxresume/bin/tmuxresume"); got != "/opt/tmuxresume/bin/tmuxresume" {
		t.Errorf("by path: %q", got)
	}
	if got := binaryFor("not-installed"); got != "" {
		t.Errorf("missing: %q", got)
	}
}

func TestReplacement(t *testing.T) {
	bin := t.TempDir()
	path := filepath.Join(bin, "tmuxresume")
	t.Setenv("PATH", bin)
	wait := func(change func()) string {
		writeScript(t, path, "exit 0")
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		go func() {
			time.Sleep(50 * time.Millisecond)
			change()
		}()
		return replacement(ctx, "tmuxresume", 10*time.Millisecond)
	}
	if got := wait(func() { writeScript(t, path, "exit 0") }); got != path {
		t.Errorf("upgraded binary not noticed: %q", got)
	}
	if got := wait(func() {}); got != "" {
		t.Errorf("unchanged binary taken for an upgrade: %q", got)
	}
	if got := wait(func() { writeScript(t, path, "exit 1") }); got != "" {
		t.Errorf("switched to a binary that doesn't run: %q", got)
	}
}

func TestReplacementFollowsAReinstalledSymlink(t *testing.T) {
	bin, cellar := t.TempDir(), t.TempDir()
	link := filepath.Join(bin, "tmuxresume")
	for _, v := range []string{"0.2.0", "0.2.1"} {
		if err := os.MkdirAll(filepath.Join(cellar, v), 0o755); err != nil {
			t.Fatal(err)
		}
		writeScript(t, filepath.Join(cellar, v, "tmuxresume"), "exit 0")
	}
	if err := os.Symlink(filepath.Join(cellar, "0.2.0", "tmuxresume"), link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() {
		time.Sleep(50 * time.Millisecond)
		_ = os.Remove(link)
		_ = os.Symlink(filepath.Join(cellar, "0.2.1", "tmuxresume"), link)
	}()
	if got := replacement(ctx, "tmuxresume", 10*time.Millisecond); got != link {
		t.Errorf("a symlink moved to a new version wasn't noticed: %q", got)
	}
}

func TestWatcherSwitchesToAnUpgradedBinary(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state, bin := t.TempDir(), t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	install := func() {
		t.Helper()
		src, err := os.Open(self)
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		tmp := filepath.Join(bin, "tmuxresume.new")
		dst, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(dst, src); err != nil {
			t.Fatal(err)
		}
		dst.Close()
		if err := os.Rename(tmp, filepath.Join(bin, "tmuxresume")); err != nil {
			t.Fatal(err)
		}
	}
	install()
	if err := os.WriteFile(filepath.Join(state, "config.toml"), []byte("[watch]\ninterval = \"500ms\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sock := fmt.Sprintf("tmuxresume-upgrade-%d", os.Getpid())
	tmux := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("tmux", append([]string{"-L", sock}, args...)...)
		cmd.Env = append(os.Environ(), "TMUX=", "SHELL=/bin/sh", asTmuxresume+"=1", "PATH="+bin+":"+os.Getenv("PATH"),
			"TMUXRESUME_HOME="+state, "TMUXRESUME_CONFIG="+filepath.Join(state, "config.toml"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("-f", "/dev/null", "new-session", "-d")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	tmux("run-shell", "-b", "tmuxresume watch")

	logged := func(want string, times int) {
		t.Helper()
		var log string
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			data, _ := os.ReadFile(filepath.Join(state, sock, "watch.log"))
			if log = string(data); strings.Count(log, want) >= times {
				return
			}
		}
		t.Fatalf("watch.log never said %q %d times:\n%s", want, times, log)
	}
	logged("watching tmux socket", 1)
	if v := tmux("show-options", "-gqv", "@tmuxresume-watcher"); v != "test" {
		t.Errorf("watcher reports version %q", v)
	}
	install()
	logged("switching to the updated tmuxresume at "+filepath.Join(bin, "tmuxresume"), 1)
	logged("watching tmux socket", 2)
}

func TestDoctorAndInitNameTheWatchersVersion(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	sock := fmt.Sprintf("tmuxresume-version-%d", os.Getpid())
	tmux := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
	}
	tmux("new-session", "-d")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	conf := filepath.Join(state, "tmux.conf")
	if err := os.WriteFile(conf, []byte(watchLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	holder := &app{}
	if err := holder.setup(sock, ""); err != nil {
		t.Fatal(err)
	}
	lock, err := holder.store.Lock(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	run := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		root := newRoot(&app{in: strings.NewReader(""), out: &out, errOut: &out}, "0.2.1")
		root.SetArgs(append([]string{"-L", sock}, args...))
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	for _, tc := range []struct{ version, doctor, init string }{
		{"0.2.1", "watcher    recording\n", "Already recording the running tmux server"},
		{"", "recording with an older tmuxresume; restart tmux to switch to 0.2.1", "An older tmuxresume is recording this tmux server; restart tmux to switch to 0.2.1"},
		{"0.2.0", "recording with 0.2.0; it switches to 0.2.1 by itself", "Recording with 0.2.0, which switches to 0.2.1 by itself"},
	} {
		if tc.version == "" {
			tmux("set-option", "-gu", "@tmuxresume-watcher")
		} else {
			tmux("set-option", "-g", "@tmuxresume-watcher", tc.version)
		}
		if out := run("doctor"); !strings.Contains(out, tc.doctor) {
			t.Errorf("watcher %q: doctor said:\n%s", tc.version, out)
		}
		if out := run("init", "--yes", "--file", conf); !strings.Contains(out, tc.init) {
			t.Errorf("watcher %q: init said:\n%s", tc.version, out)
		}
	}
}
