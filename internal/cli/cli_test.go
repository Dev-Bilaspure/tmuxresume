package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/config"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

func TestTracking(t *testing.T) {
	cases := []struct {
		name       string
		track      []string
		ignore     []string
		names      []string
		add        bool
		wantTrack  []string
		wantIgnore []string
	}{
		{"first track replaces default", []string{"*"}, nil, []string{"dev"}, true, []string{"dev"}, nil},
		{"track appends", []string{"dev"}, nil, []string{"schema", "dev"}, true, []string{"dev", "schema"}, nil},
		{"track undoes an untrack", []string{"*"}, []string{"dev"}, []string{"dev"}, true, []string{"*"}, []string{}},
		{"track lifts ignore within a list", []string{"web"}, []string{"dev"}, []string{"dev"}, true, []string{"web", "dev"}, []string{}},
		{"undo one and add another, in either order", []string{"*"}, []string{"a"}, []string{"a", "b"}, true, []string{"a", "b"}, []string{}},
		{"add one and undo another", []string{"*"}, []string{"a"}, []string{"b", "a"}, true, []string{"b", "a"}, []string{}},
		{"undo several", []string{"*"}, []string{"a", "b"}, []string{"a", "b"}, true, []string{"*"}, []string{}},
		{"untrack removes", []string{"dev", "schema"}, nil, []string{"dev"}, false, []string{"schema"}, nil},
		{"untrack under wildcard ignores", []string{"*"}, nil, []string{"scratch"}, false, []string{"*"}, []string{"scratch"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{Track: tc.track, Ignore: tc.ignore}
			track, ignore := tracking(cfg, tc.names, tc.add)
			if !same(track, tc.wantTrack) || !same(ignore, tc.wantIgnore) {
				t.Errorf("got track=%q ignore=%q", track, ignore)
			}
		})
	}
}

func TestTrackRefusesANameAnIgnorePatternHides(t *testing.T) {
	state := t.TempDir()
	cfgPath := filepath.Join(state, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(`ignore = ["tmp-*"]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", cfgPath)
	var out bytes.Buffer
	root := newRoot(&app{in: strings.NewReader(""), out: &out, errOut: &out}, "test")
	root.SetArgs([]string{"track", "tmp-x"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), `ignored by "tmp-*"`) {
		t.Errorf("got %v", err)
	}
	if data, _ := os.ReadFile(cfgPath); string(data) != `ignore = ["tmp-*"]`+"\n" {
		t.Errorf("config was changed:\n%s", data)
	}
}

func TestUntrackThenTrackRoundTrips(t *testing.T) {
	cfg := config.Default()
	track, ignore := tracking(cfg, []string{"lab-copy"}, false)
	cfg.Track, cfg.Ignore = track, ignore
	track, ignore = tracking(cfg, []string{"lab-copy"}, true)
	if !slices.Equal(track, []string{"*"}) || len(ignore) != 0 {
		t.Errorf("after untrack and track: track=%q ignore=%q", track, ignore)
	}
}

func same(a, b []string) bool {
	return len(a) == 0 && len(b) == 0 || slices.Equal(a, b)
}

func TestWithWatchLine(t *testing.T) {
	withTPM := "set -g mouse on\nset -g @plugin 'tmux-plugins/tpm'\nrun '~/.tmux/plugins/tpm/tpm'\n"
	got := withWatchLine(withTPM)
	if !strings.HasSuffix(got, watchLine+"\n\nrun '~/.tmux/plugins/tpm/tpm'\n") {
		t.Errorf("watch line not placed above TPM:\n%s", got)
	}
	if !startsWatcher(got) {
		t.Error("startsWatcher missed the inserted line")
	}

	got = withWatchLine("set -g mouse on")
	if !strings.HasPrefix(got, "set -g mouse on\n\n# tmuxresume") || !strings.HasSuffix(got, watchLine+"\n") {
		t.Errorf("unexpected append:\n%s", got)
	}

	old := "# tmuxresume: record\nrun-shell -b '/Users/me/bin/tmuxresume -S \"#{socket_path}\" watch'\nrun '~/.tmux/plugins/tpm/tpm'\n"
	want := "# tmuxresume: record\n" + watchLine + "\nrun '~/.tmux/plugins/tpm/tpm'\n"
	if got := withWatchLine(old); got != want {
		t.Errorf("old line not replaced:\n%s", got)
	}

	if startsWatcher("set -g mouse on\n# run tmuxresume watch\n") {
		t.Error("a comment should not count")
	}
}

func TestAgo(t *testing.T) {
	cases := map[time.Duration]string{
		time.Second:      "just now",
		30 * time.Second: "30s ago",
		5 * time.Minute:  "5m ago",
		3 * time.Hour:    "3h ago",
		72 * time.Hour:   "3d ago",
	}
	for d, want := range cases {
		if got := ago(d); got != want {
			t.Errorf("ago(%v) = %s, want %s", d, got, want)
		}
	}
}

func TestEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())

	sock := fmt.Sprintf("tmuxresume-cli-%d", os.Getpid())
	work, _ := filepath.EvalSymlinks(t.TempDir())
	start := exec.Command("tmux", "-L", sock, "-f", "/dev/null", "new-session", "-d", "-s", "work", "-n", "editor", "-c", work)
	start.Env = append(os.Environ(), "SHELL=/bin/sh")
	if out, err := start.CombinedOutput(); err != nil {
		t.Fatalf("start tmux: %v: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	if err := exec.Command("tmux", "-L", sock, "new-window", "-t", "=work:4", "-n", "logs", "-c", work).Run(); err != nil {
		t.Fatal(err)
	}

	answer := func(input string, args ...string) (string, error) {
		var out bytes.Buffer
		a := &app{in: strings.NewReader(input), out: &out, errOut: &out, interactive: input != ""}
		root := newRoot(a, "test")
		root.SetArgs(append([]string{"-L", sock}, args...))
		err := root.Execute()
		return out.String(), err
	}
	execute := func(args ...string) (string, error) { return answer("", args...) }
	run := func(args ...string) string {
		t.Helper()
		out, err := execute(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}

	if out := run("ls"); !strings.Contains(out, "No saved sessions") {
		t.Errorf("ls before save:\n%s", out)
	}
	if out := run("save"); !strings.Contains(out, "Saved work (2 windows, 2 panes)") {
		t.Errorf("save:\n%s", out)
	}
	if out := run("ls"); !strings.Contains(out, "work") || !strings.Contains(out, "running") {
		t.Errorf("ls:\n%s", out)
	}
	if out := run("show", "work"); !strings.Contains(out, "4: logs") {
		t.Errorf("show:\n%s", out)
	}
	if out := run("resume", "work", "--as", "copy", "--detached"); !strings.Contains(out, "copy is ready") {
		t.Errorf("resume:\n%s", out)
	}
	if err := exec.Command("tmux", "-L", sock, "has-session", "-t", "=copy").Run(); err != nil {
		t.Error("restored session is not running")
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"resume", "work", "--as", "copy"}, "a session named copy is already running; pick another name for --as"},
		{[]string{"resume", "work", "--snapshot", "20261209T084758.562Z", "--as", "copy"}, "a session named copy is already running"},
		{[]string{"resume", "work", "--snapshot", "20261209T084758.562Z"}, "work is running; rebuild the snapshot under another name with --as"},
		{[]string{"resume", "--all", "work"}, "--all"},
		{[]string{"resume", "--all", "--as", "x"}, "--all"},
		{[]string{"resume", "work", "--as", "a.b"}, "can't contain"},
		{[]string{"resume", "--as", "web-2"}, "need a session name"},
		{[]string{"resume", "--snapshot", "20261209T084758.562Z"}, "need a session name"},
	} {
		if out, err := execute(tc.args...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: got %v, want an error saying %q\n%s", tc.args, err, tc.want, out)
		}
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = execute("resume", "work", "--as", "twin", "--detached") })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Errorf("concurrent resumes: %v", err)
	}
	windows, _ := exec.Command("tmux", "-L", sock, "list-windows", "-t", "=twin", "-F", "#{window_name}").Output()
	if got := strings.Fields(string(windows)); !slices.Equal(got, []string{"editor", "logs"}) {
		t.Errorf("concurrent resumes built %v", got)
	}

	if out := run("resume", "missing", "--create", "--detached"); !strings.Contains(out, "missing is ready") {
		t.Errorf("resume --create:\n%s", out)
	}
	if out := run("resume", "ghost", "--create", "--dry-run"); !strings.Contains(out, "tmux new-session -d -s ghost") {
		t.Errorf("resume --create --dry-run:\n%s", out)
	}
	if exec.Command("tmux", "-L", sock, "has-session", "-t", "=ghost").Run() == nil {
		t.Error("dry run created a session")
	}
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock}, args...)...).Output()
		if err != nil {
			t.Fatalf("tmux %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("kill-session", "-t", "=work")
	tmux("new-session", "-d", "-s", "work", "-c", work)
	if out := run("ls"); !strings.Contains(out, "saved (name in use)") {
		t.Errorf("ls with a new session holding the name:\n%s", out)
	}
	if out := run("save"); !strings.Contains(out, "Kept the saved work") {
		t.Errorf("bare save overwrote the saved session:\n%s", out)
	}
	if out := run("resume", "work"); !strings.Contains(out, "is a new session") {
		t.Errorf("non-interactive resume of a new session:\n%s", out)
	}
	if out, err := answer("y\n", "resume", "work", "--detached"); err != nil || !strings.Contains(out, "work is ready") {
		t.Fatalf("replace: %v\n%s", err, out)
	}
	if got := strings.Fields(tmux("list-windows", "-t", "=work", "-F", "#{window_name}")); !slices.Equal(got, []string{"editor", "logs"}) {
		t.Errorf("replaced session has windows %v", got)
	}
	if strings.Contains(tmux("list-sessions", "-F", "#{session_name}"), "replaced") {
		t.Error("the new session was not closed after replacing it")
	}

	if out := run("track", "work"); !strings.Contains(out, "Tracking work") {
		t.Errorf("track:\n%s", out)
	}
	if out := run("save"); strings.Contains(out, "copy") {
		t.Errorf("untracked session saved:\n%s", out)
	}
	if out := run("forget", "work"); !strings.Contains(out, "Forgot work") {
		t.Errorf("forget:\n%s", out)
	}
}

func TestRestoreOnStart(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")

	sock := fmt.Sprintf("tmuxresume-start-%d", os.Getpid())
	work, _ := filepath.EvalSymlinks(t.TempDir())
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	sessions := func() []string { return strings.Fields(tmux("list-sessions", "-F", "#{session_name}")) }
	// tmux 3.3 can refuse a new server while the old one is still exiting.
	killServer := func() {
		t.Helper()
		tmux("kill-server")
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			out, _ := exec.Command("tmux", "-L", sock, "list-sessions").CombinedOutput()
			if strings.Contains(string(out), "no server running") {
				return
			}
		}
		t.Fatal("tmux server did not exit")
	}
	start := func() {
		t.Helper()
		var out bytes.Buffer
		a := &app{in: strings.NewReader(""), out: &out, errOut: &out}
		if err := a.setup(sock, ""); err != nil {
			t.Fatal(err)
		}
		a.cfg.Restore.OnStart = true
		a.restoreOnStart()
		t.Log(out.String())
	}

	tmux("new-session", "-d", "-s", "proj", "-n", "code", "-c", work)
	tmux("new-window", "-t", "=proj:", "-n", "logs", "-c", work)
	tmux("new-session", "-d", "-s", "notes", "-c", work)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if cmds := strings.Fields(tmux("list-panes", "-a", "-F", "#{pane_current_command}")); !slices.ContainsFunc(cmds, func(c string) bool { return c != "sh" }) {
			break
		}
	}
	var out bytes.Buffer
	saver := &app{in: strings.NewReader(""), out: &out, errOut: &out}
	if err := saver.setup(sock, ""); err != nil {
		t.Fatal(err)
	}
	if err := saver.save(nil); err != nil {
		t.Fatal(err)
	}
	killServer()

	tmux("new-session", "-d", "-c", work)
	start()
	if got := sessions(); !slices.Equal(got, []string{"notes", "proj"}) {
		t.Errorf("after a plain start: %v", got)
	}

	tmux("kill-session", "-t", "=notes")
	start()
	if got := sessions(); !slices.Equal(got, []string{"proj"}) {
		t.Errorf("restored twice on one server: %v", got)
	}
	killServer()

	tmux("new-session", "-d", "-s", "proj", "-c", work)
	start()
	if got := sessions(); !slices.Equal(got, []string{"notes", "proj"}) {
		t.Errorf("after starting as proj: %v", got)
	}
	if got := strings.Fields(tmux("list-windows", "-t", "=proj", "-F", "#{window_name}")); !slices.Equal(got, []string{"code", "logs"}) {
		t.Errorf("empty proj was not swapped for the saved one: %v", got)
	}
}

func TestGroupedSessions(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")

	sock := fmt.Sprintf("tmuxresume-group-%d", os.Getpid())
	work, _ := filepath.EvalSymlinks(t.TempDir())
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	killServer := func() {
		t.Helper()
		tmux("kill-server")
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			out, _ := exec.Command("tmux", "-L", sock, "list-sessions").CombinedOutput()
			if strings.Contains(string(out), "no server running") {
				return
			}
		}
		t.Fatal("tmux server did not exit")
	}
	execute := func(args ...string) (string, error) {
		var out bytes.Buffer
		root := newRoot(&app{in: strings.NewReader(""), out: &out, errOut: &out}, "test")
		root.SetArgs(append([]string{"-L", sock}, args...))
		err := root.Execute()
		return out.String(), err
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := execute(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	windows := func(session string) []string {
		return strings.Fields(tmux("list-windows", "-t", "="+session, "-F", "#{window_id}"))
	}
	current := func(session string) string {
		return tmux("display-message", "-p", "-t", "="+session+":", "#{window_name}")
	}
	grouped := func(sessions ...string) {
		t.Helper()
		want := windows(sessions[0])
		for _, s := range sessions {
			if got := windows(s); len(want) != 2 || !slices.Equal(got, want) {
				t.Errorf("%s has windows %v, %s has %v", sessions[0], want, s, got)
			}
		}
		if names := strings.Fields(tmux("list-windows", "-t", "="+sessions[0], "-F", "#{window_name}")); !slices.Equal(names, []string{"code", "logs"}) {
			t.Errorf("windows are %v", names)
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			typed := strings.Count(tmux("capture-pane", "-p", "-J", "-t", "="+sessions[0]+":logs"), "sleep 300")
			if typed == 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("sleep 300 was typed %d times", typed)
				break
			}
		}
		if current("main") != "code" || current("side") != "logs" {
			t.Errorf("main shows %s and side %s, want code and logs", current("main"), current("side"))
		}
	}

	tmux("new-session", "-d", "-s", "main", "-n", "code", "-c", work)
	tmux("new-window", "-t", "=main:", "-n", "logs", "-c", work, "sleep 300")
	tmux("new-session", "-d", "-t", "=main", "-s", "side")
	tmux("new-session", "-d", "-s", "notes", "-c", work)
	tmux("select-window", "-t", "=main:code")
	tmux("select-window", "-t", "=side:logs")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		run("save")
		if strings.Contains(run("show", "main"), "command  sleep 300") {
			break
		}
	}

	tmux("kill-session", "-t", "=side")
	if out := run("resume", "side", "--detached"); !strings.Contains(out, "side is ready") {
		t.Errorf("resume side:\n%s", out)
	}
	if got := windows("side"); !slices.Equal(got, windows("main")) || current("side") != "logs" {
		t.Errorf("side came back with %v showing %s, main has %v", got, current("side"), windows("main"))
	}

	run("save")
	history, err := store.Store{Dir: filepath.Join(state, sock)}.History("main")
	if err != nil || len(history) == 0 {
		t.Fatalf("history: %v, %v", history, err)
	}
	run("resume", "main", "--snapshot", history[0].ID, "--as", "older", "--detached")
	if got := tmux("display-message", "-p", "-t", "=older:", "#{session_grouped}:#{@tmuxresume-group}"); got != "0:" {
		t.Errorf("a rebuilt older snapshot is grouped: %q", got)
	}
	if slices.ContainsFunc(windows("older"), func(w string) bool { return slices.Contains(windows("main"), w) }) {
		t.Error("an older snapshot shares windows with the running group")
	}
	tmux("kill-session", "-t", "=older")
	killServer()

	tmux("new-session", "-d", "-s", "boot", "-c", work)
	dry := run("resume", "--all", "--dry-run")
	if n := strings.Count(dry, "new-session -d -s"); n != 2 || !strings.Contains(dry, "new-session -d -t '=main' -s side") {
		t.Errorf("dry run builds %d sessions:\n%s", n, dry)
	}
	run("resume", "--all")
	grouped("main", "side")
	if got := windows("notes"); len(got) != 1 || slices.Contains(windows("main"), got[0]) {
		t.Errorf("notes has windows %v", got)
	}

	killServer()
	tmux("new-session", "-d", "-s", "boot", "-c", work)
	run("resume", "side", "--detached")
	run("resume", "main", "--detached")
	grouped("side", "main")

	killServer()
	tmux("new-session", "-d", "-s", "boot", "-c", work)
	var wg sync.WaitGroup
	for _, name := range []string{"main", "side", "main", "side"} {
		wg.Go(func() {
			if out, err := execute("resume", name, "--detached"); err != nil {
				t.Errorf("resume %s: %v\n%s", name, err, out)
			}
		})
	}
	wg.Wait()
	grouped("main", "side")

	killServer()
	tmux("new-session", "-d", "-c", work)
	var out bytes.Buffer
	a := &app{in: strings.NewReader(""), out: &out, errOut: &out}
	if err := a.setup(sock, ""); err != nil {
		t.Fatal(err)
	}
	a.cfg.Restore.OnStart = true
	a.restoreOnStart()
	grouped("main", "side")
	if got := strings.Fields(tmux("list-sessions", "-F", "#{session_name}")); !slices.Equal(got, []string{"main", "notes", "side"}) {
		t.Errorf("after restoring on start: %v\n%s", got, out.String())
	}
}

func TestLinkedWindows(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")
	if err := os.WriteFile(filepath.Join(state, "config.toml"), []byte("[restore]\nrun = [\"sleep *\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	sock := fmt.Sprintf("tmuxresume-link-%d", os.Getpid())
	work, _ := filepath.EvalSymlinks(t.TempDir())
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	killServer := func() {
		t.Helper()
		tmux("kill-server")
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			out, _ := exec.Command("tmux", "-L", sock, "list-sessions").CombinedOutput()
			if strings.Contains(string(out), "no server running") {
				return
			}
		}
		t.Fatal("tmux server did not exit")
	}
	execute := func(args ...string) (string, error) {
		var out bytes.Buffer
		root := newRoot(&app{in: strings.NewReader(""), out: &out, errOut: &out}, "test")
		root.SetArgs(append([]string{"-L", sock}, args...))
		err := root.Execute()
		return out.String(), err
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := execute(args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	id := func(target string) string {
		return tmux("display-message", "-p", "-t", target, "#{window_id}")
	}
	linked := func(typed int) {
		t.Helper()
		if id("=solo:4") != id("=main:1") || id("=view:2") != id("=main:0") {
			t.Errorf("solo:4 is %s and view:2 is %s, main has %s and %s", id("=solo:4"), id("=view:2"), id("=main:0"), id("=main:1"))
		}
		if side, main := tmux("list-windows", "-t", "=side", "-F", "#{window_id}"), tmux("list-windows", "-t", "=main", "-F", "#{window_id}"); side != main {
			t.Errorf("side has %q, main has %q", side, main)
		}
		if got := tmux("list-windows", "-t", "=view", "-F", "#{window_index}:#{window_active}"); got != "2:1" {
			t.Errorf("view has windows %q", got)
		}
		if id("=solo:0") == id("=main:0") || id("=solo:0") == id("=main:1") {
			t.Error("solo's own window is shared")
		}
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			got := strings.Count(tmux("capture-pane", "-p", "-J", "-t", "=main:1"), "sleep 300")
			if got == typed {
				break
			}
			if time.Now().After(deadline) {
				t.Errorf("sleep 300 was typed %d times, want %d", got, typed)
				break
			}
		}
	}

	tmux("new-session", "-d", "-s", "main", "-n", "code", "-c", work)
	tmux("new-window", "-t", "=main:1", "-n", "logs", "-c", work, "sleep 300")
	tmux("new-session", "-d", "-t", "=main", "-s", "side")
	tmux("new-session", "-d", "-s", "solo", "-n", "notes", "-c", work)
	tmux("link-window", "-s", "=main:1", "-t", "=solo:4")
	tmux("new-session", "-d", "-s", "view", "-c", work)
	tmux("link-window", "-s", "=main:0", "-t", "=view:2")
	tmux("kill-window", "-t", "=view:0")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		run("save")
		if strings.Contains(run("show", "solo"), "command  sleep 300") {
			break
		}
	}

	tmux("kill-session", "-t", "=solo")
	tmux("kill-session", "-t", "=view")
	run("resume", "solo", "--detached")
	run("resume", "view", "--detached")
	linked(0)

	run("save")
	history, err := store.Store{Dir: filepath.Join(state, sock)}.History("solo")
	if err != nil || len(history) == 0 {
		t.Fatalf("history: %v, %v", history, err)
	}
	run("resume", "solo", "--snapshot", history[0].ID, "--as", "older", "--detached")
	if id("=older:4") == id("=main:1") || tmux("display-message", "-p", "-t", "=older:4", "#{@tmuxresume-link}") != "" {
		t.Error("an older snapshot shares a window with main")
	}
	tmux("kill-session", "-t", "=older")
	tmux("kill-session", "-t", "=solo")
	tmux("kill-session", "-t", "=view")
	run("save")
	killServer()

	tmux("new-session", "-d", "-s", "boot", "-c", work)
	dry := run("resume", "--all", "--dry-run")
	for _, want := range []string{
		"link-window -d -s '=main:1' -t '=solo:4'",
		"link-window -d -k -s '=main:0' -t '=view:2'",
		"kill-window -t '=view:0'",
	} {
		if !strings.Contains(dry, want) {
			t.Errorf("dry run doesn't %s:\n%s", want, dry)
		}
	}
	if n := strings.Count(dry, "sleep 300"); n != 1 {
		t.Errorf("dry run types sleep 300 %d times:\n%s", n, dry)
	}
	run("resume", "--all")
	linked(1)

	killServer()
	tmux("new-session", "-d", "-s", "boot", "-c", work)
	for _, name := range []string{"view", "solo", "side", "main"} {
		run("resume", name, "--detached")
	}
	linked(1)

	killServer()
	tmux("new-session", "-d", "-s", "boot", "-c", work)
	var wg sync.WaitGroup
	for _, name := range []string{"view", "solo", "main", "side", "solo", "view"} {
		wg.Go(func() {
			if out, err := execute("resume", name, "--detached"); err != nil {
				t.Errorf("resume %s: %v\n%s", name, err, out)
			}
		})
	}
	wg.Wait()
	linked(1)

	killServer()
	tmux("new-session", "-d", "-s", "boot", "-c", work)
	run("resume", "main", "--detached")
	tmux("kill-session", "-t", "=boot")
	run("save")
	killServer()
	tmux("new-session", "-d", "-s", "boot", "-c", work)
	run("resume", "--all")
	linked(1)

	killServer()
	tmux("new-session", "-d", "-c", work)
	var out bytes.Buffer
	a := &app{in: strings.NewReader(""), out: &out, errOut: &out}
	if err := a.setup(sock, ""); err != nil {
		t.Fatal(err)
	}
	a.cfg.Restore.OnStart = true
	a.restoreOnStart()
	linked(1)
	if got := strings.Fields(tmux("list-sessions", "-F", "#{session_name}")); !slices.Equal(got, []string{"main", "side", "solo", "view"}) {
		t.Errorf("after restoring on start: %v\n%s", got, out.String())
	}
}

func TestPickerKey(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	t.Setenv("TMUX", "")
	sock := fmt.Sprintf("tmuxresume-key-%d", os.Getpid())
	tmux := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
	}
	tmux("new-session", "-d")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })

	var out bytes.Buffer
	a := &app{out: &out, errOut: &out}
	if err := a.setup(sock, ""); err != nil {
		t.Fatal(err)
	}
	if !a.hasPopups() {
		t.Skip("tmux has no popups")
	}

	a.bindPicker("R")
	if got := a.binding("R"); !isPicker(got) {
		t.Fatalf("R is bound to %q", got)
	}
	a.bindPicker("R")
	a.unbindPicker("R")
	if got := a.binding("R"); got != "" {
		t.Errorf("R still bound to %q", got)
	}

	tmux("bind-key", "-T", "prefix", "T", "display-message", "mine")
	a.bindPicker("T")
	a.unbindPicker("T")
	if got := a.binding("T"); !strings.Contains(got, "mine") {
		t.Errorf("took over a key bound to something else: %q", got)
	}
	if !strings.Contains(out.String(), "prefix + T is taken") {
		t.Errorf("no warning about the taken key: %q", out.String())
	}
}

func TestLiveConfigChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	var keys []string
	l := &liveConfig{path: path, cfg: config.Default(), changed: func(old, cur config.Config) {
		keys = append(keys, old.Picker.Key+">"+cur.Picker.Key)
	}}
	write := func(content string, at time.Time) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	l.reload()
	write("[picker]\nkey = \"C-r\"\n", time.Now().Add(-time.Hour))
	l.reload()
	l.reload()
	write("[picker]\nkey = \"\"\n", time.Now())
	l.reload()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	l.reload()
	if want := []string{"R>C-r", "C-r>", ">R"}; !slices.Equal(keys, want) {
		t.Errorf("changes %q, want %q", keys, want)
	}
}

func TestImport(t *testing.T) {
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		root := newRoot(&app{out: &out, errOut: &out}, "test")
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	save := "../resurrect/testdata/last.txt"
	if out := run("import", save); !strings.Contains(out, "Imported dev (3 windows)") || !strings.Contains(out, "Imported ops (2 windows)") {
		t.Errorf("first import:\n%s", out)
	}
	if out := run("import", save); !strings.Contains(out, "Skipped dev") || strings.Contains(out, "Imported") {
		t.Errorf("second import:\n%s", out)
	}
	if out := run("show", "dev"); !strings.Contains(out, "vim notes.txt") || !strings.Contains(out, "claude") {
		t.Errorf("show dev:\n%s", out)
	}
}

func TestReopenInAGroup(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())

	sock := fmt.Sprintf("tmuxresume-reopen-group-%d", os.Getpid())
	work, _ := filepath.EvalSymlinks(t.TempDir())
	tmux := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("tmux", append([]string{"-L", sock}, args...)...)
		cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "main", "-n", "editor", "-c", work)
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	tmux("new-window", "-d", "-t", "=main:1", "-n", "logs", "-c", work, "sleep 300")
	tmux("new-session", "-d", "-t", "=main", "-s", "side")

	answer := func(input string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		a := &app{in: strings.NewReader(input), out: &out, errOut: &out, interactive: input != ""}
		root := newRoot(a, "test")
		root.SetArgs(append([]string{"-L", sock}, args...))
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		answer("", "save")
		if strings.Contains(answer("", "show", "side"), "command  sleep 300") {
			break
		}
	}

	tmux("kill-window", "-t", "=main:1")
	if out := answer("", "reopen"); strings.Count(out, "window logs") != 1 {
		t.Errorf("closed but not saved yet:\n%s", out)
	}
	answer("", "save")
	if out := answer("", "reopen"); strings.Count(out, "window logs") != 1 {
		t.Errorf("closed and saved:\n%s", out)
	}
	if out := answer("\r", "reopen"); !strings.Contains(out, "Reopened window logs") {
		t.Errorf("reopen:\n%s", out)
	}
	if out := answer("", "reopen"); !strings.Contains(out, "Nothing closed") {
		t.Errorf("after reopening:\n%s", out)
	}
	main := tmux("list-windows", "-t", "=main", "-F", "#{window_id}:#{window_name}")
	if side := tmux("list-windows", "-t", "=side", "-F", "#{window_id}:#{window_name}"); side != main || strings.Count(main, "logs") != 1 {
		t.Errorf("main has %q, side has %q", main, side)
	}
}

func TestReopen(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())

	sock := fmt.Sprintf("tmuxresume-reopen-%d", os.Getpid())
	work, _ := filepath.EvalSymlinks(t.TempDir())
	tmux := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("tmux", append([]string{"-L", sock}, args...)...)
		cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "work", "-n", "editor", "-x", "160", "-y", "40", "-c", work)
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	tmux("split-window", "-h", "-t", "=work:0", "-c", work, "sleep 301")
	tmux("new-window", "-d", "-t", "=work:4", "-n", "logs", "-c", work, "sleep 300")
	layout := tmux("display-message", "-p", "-t", "=work:0", "#{window_layout}")

	answer := func(input string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		a := &app{in: strings.NewReader(input), out: &out, errOut: &out, interactive: input != ""}
		root := newRoot(a, "test")
		root.SetArgs(append([]string{"-L", sock}, args...))
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	windows := func() string { return tmux("list-windows", "-t", "=work", "-F", "#{window_index}:#{window_name}") }

	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		answer("", "save")
		if out := answer("", "show", "work"); strings.Contains(out, "command  sleep 300") && strings.Contains(out, "command  sleep 301") {
			break
		}
	}
	if out := answer("", "reopen"); !strings.Contains(out, "Nothing closed") {
		t.Errorf("reopen with nothing closed:\n%s", out)
	}
	tmux("kill-window", "-t", "=work:4")
	if out := answer("", "reopen"); !strings.Contains(out, "work  window logs  sleep 300  just now") {
		t.Errorf("closed but not saved yet:\n%s", out)
	}
	answer("", "save")
	if out := answer("\r", "reopen"); !strings.Contains(out, "Reopened window logs in work.") {
		t.Errorf("reopen:\n%s", out)
	}
	if got := windows(); got != "0:editor\n4:logs" {
		t.Errorf("windows after reopening: %s", got)
	}
	if out := answer("", "reopen"); !strings.Contains(out, "Nothing closed") {
		t.Errorf("offered a window that is open again:\n%s", out)
	}

	answer("", "save")
	tmux("kill-pane", "-t", "=work:0.1")
	if out := answer("\r", "reopen"); !strings.Contains(out, "Reopened pane in editor in work.") {
		t.Errorf("reopen pane:\n%s", out)
	}
	cells := regexp.MustCompile(`^[0-9a-f]+,|(\d+x\d+,\d+,\d+),\d+|,"I":"%\d+"`)
	if got := tmux("display-message", "-p", "-t", "=work:0", "#{window_layout}"); cells.ReplaceAllString(got, "$1") != cells.ReplaceAllString(layout, "$1") {
		t.Errorf("layout after reopening the pane: %s, was %s", got, layout)
	}
	if got := tmux("display-message", "-p", "-t", "=work:0.1", "#{pane_current_path}"); got != work {
		t.Errorf("reopened pane is in %s", got)
	}

	answer("", "save")
	tmux("kill-window", "-t", "=work:4")
	out := answer("j\r")
	if !strings.Contains(out, "Closed recently") || !strings.Contains(out, "Reopened window logs in work.") {
		t.Errorf("picking a closed window from the menu:\n%s", out)
	}

	answer("", "save")
	tmux("kill-session", "-t", "=work")
	if out := answer("", "resume", "work", "--detached"); !strings.Contains(out, "work is ready") {
		t.Fatalf("resume:\n%s", out)
	}
	if out := answer("", "reopen"); !strings.Contains(out, "Nothing closed") {
		t.Errorf("a rebuilt session offered its old windows:\n%s", out)
	}
}

func TestConfirmReadsOneAnswerAtATime(t *testing.T) {
	a := &app{in: strings.NewReader("y\nn\ny\n"), out: &bytes.Buffer{}}
	var got []bool
	for range 4 {
		got = append(got, a.confirm("?"))
	}
	if !slices.Equal(got, []bool{true, false, true, false}) {
		t.Errorf("answers %v", got)
	}
}

func TestWriteFileKeepsSymlinksAndMode(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "tmux.conf")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, ".tmux.conf")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(link); err != nil || target != real {
		t.Errorf("link now points to %q (%v)", target, err)
	}
	data, _ := os.ReadFile(real)
	info, _ := os.Stat(real)
	if string(data) != "new" || info.Mode().Perm() != 0o600 {
		t.Errorf("file holds %q with mode %v", data, info.Mode().Perm())
	}
	if entries, _ := os.ReadDir(filepath.Dir(real)); len(entries) != 1 {
		t.Errorf("left files behind: %v", entries)
	}
}

func TestReopenTwoPanesOfAWindow(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	sock := fmt.Sprintf("tmuxresume-panes-%d", os.Getpid())
	dirs := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	for i := range dirs {
		dirs[i], _ = filepath.EvalSymlinks(dirs[i])
	}
	tmux := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("tmux", append([]string{"-L", sock}, args...)...)
		cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "work", "-x", "160", "-y", "40", "-c", dirs[0])
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	tmux("split-window", "-h", "-t", "=work:0", "-c", dirs[1])
	tmux("split-window", "-v", "-t", "=work:0.1", "-c", dirs[2])
	layout := tmux("display-message", "-p", "-t", "=work:0", "#{window_layout}")
	answer := func(input string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		a := &app{in: strings.NewReader(input), out: &out, errOut: &out, interactive: input != ""}
		root := newRoot(a, "test")
		root.SetArgs(append([]string{"-L", sock}, args...))
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	settled := func() string {
		t.Helper()
		var got string
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if got = tmux("list-panes", "-t", "=work:0", "-F", "#{pane_current_path}"); got == strings.Join(dirs, "\n") {
				break
			}
		}
		return got
	}
	settled()
	answer("", "save")
	tmux("kill-pane", "-t", "=work:0.2")
	tmux("kill-pane", "-t", "=work:0.1")
	answer("", "save")
	answer("\r", "reopen")
	answer("\r", "reopen")
	if got := settled(); got != strings.Join(dirs, "\n") {
		t.Errorf("panes came back as\n%s\nwant\n%s", got, strings.Join(dirs, "\n"))
	}
	cells := regexp.MustCompile(`^[0-9a-f]+,|(\d+x\d+,\d+,\d+),\d+|,"I":"%\d+"`)
	if got := tmux("display-message", "-p", "-t", "=work:0", "#{window_layout}"); cells.ReplaceAllString(got, "$1") != cells.ReplaceAllString(layout, "$1") {
		t.Errorf("layout %s, was %s", got, layout)
	}
}

func TestCompletion(t *testing.T) {
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	sockets := socketDir(t)
	t.Setenv("TMUX_TMPDIR", sockets)

	save := func(socket, name string, windows int, at time.Time) {
		t.Helper()
		s := snapshot.Snapshot{Version: snapshot.Version, Session: name, SavedAt: at}
		for i := range windows {
			s.Windows = append(s.Windows, snapshot.Window{Index: i, Panes: []snapshot.Pane{{Cwd: "/"}}})
		}
		s.Windows[0].Panes[0].Program = snapshot.Program{Kind: snapshot.Agent, Agent: &snapshot.AgentSession{Tool: "claude"}}
		if err := (store.Store{Dir: filepath.Join(state, socket)}).Save(s, 20); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	save("default", "dev", 2, now.Add(-3*time.Hour))
	save("default", "dev", 4, now.Add(-time.Hour))
	save("default", "web", 1, now.Add(-time.Minute))
	save("trial", "scratch", 1, now)

	dir := filepath.Join(sockets, "tmux-"+strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", filepath.Join(dir, "work"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	complete := func(args ...string) []string {
		t.Helper()
		var out bytes.Buffer
		a := &app{in: strings.NewReader(""), out: &out, errOut: &out}
		root := newRoot(a, "test")
		root.SetOut(&out)
		root.SetArgs(append([]string{"__complete"}, args...))
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(out.String()), "\n")
	}
	cases := []struct {
		args []string
		want []string
	}{
		{[]string{"resume", ""}, []string{"dev\t4 windows, 1 agent, saved 1h ago", "web\t1 window, 1 agent, saved 1m ago", ":4"}},
		{[]string{"resume", "dev", ""}, []string{":4"}},
		{[]string{"forget", "dev", ""}, []string{"web\t1 window, 1 agent, saved 1m ago", ":4"}},
		{[]string{"-L", "trial", "show", ""}, []string{"scratch\t1 window, 1 agent, saved just now", ":4"}},
		{[]string{"ls", ""}, []string{":4"}},
		{[]string{"reopen", ""}, []string{":4"}},
		{[]string{"doctor", ""}, []string{":4"}},
		{[]string{"resume", "--as", ""}, []string{":4"}},
		{[]string{"-L", ""}, []string{"work\ttmux server", ":4"}},
		{[]string{"import", ""}, []string{":0"}},
		{[]string{"init", "--file", ""}, []string{":0"}},
	}
	for _, tc := range cases {
		if got := complete(tc.args...); !slices.Equal(got, tc.want) {
			t.Errorf("%q:\n got %q\nwant %q", tc.args, got, tc.want)
		}
	}

	got := complete("resume", "dev", "--snapshot", "")
	if len(got) != 2 || !strings.Contains(got[0], "\t"+stamp(now.Add(-3*time.Hour), now)+", 2 windows, 2 panes, 1 agent") || got[1] != ":36" {
		t.Errorf("snapshots: %q", got)
	}
	commands := strings.Join(complete(""), "\n")
	for _, want := range []string{"resume\tRebuild a saved session", "reopen\tBring back a window or pane you closed", "completion\t"} {
		if !strings.Contains(commands, want) {
			t.Errorf("command list lacks %q:\n%s", want, commands)
		}
	}
	for _, hidden := range []string{"watch", "popup", "start-pane"} {
		if strings.Contains(commands, "\n"+hidden+"\t") {
			t.Errorf("hidden command %s offered", hidden)
		}
	}
}

func TestCompletionWithTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	if err := os.WriteFile(filepath.Join(state, "config.toml"), []byte(`ignore = ["scratch"]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sock := "completion"
	tmux := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tmux", append([]string{"-L", sock}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
	}
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "work")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	tmux("new-window", "-t", "=work:")
	tmux("new-session", "-d", "-s", "scratch")
	s := snapshot.Snapshot{Version: snapshot.Version, Session: "old", SavedAt: time.Now().Add(-2 * time.Hour), Windows: []snapshot.Window{{Panes: []snapshot.Pane{{Cwd: "/"}}}}}
	if err := (store.Store{Dir: filepath.Join(state, sock)}).Save(s, 20); err != nil {
		t.Fatal(err)
	}
	s.Session, s.SavedAt = "work", time.Now()
	if err := (store.Store{Dir: filepath.Join(state, sock)}).Save(s, 20); err != nil {
		t.Fatal(err)
	}

	complete := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		a := &app{in: strings.NewReader(""), out: &out, errOut: &out}
		root := newRoot(a, "test")
		root.SetOut(&out)
		root.SetArgs(append([]string{"__complete", "-L", sock}, args...))
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out.String())
	}
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"track", ""}, "scratch\t1 window, running, not tracked\nwork\t2 windows, running\n:4"},
		{[]string{"save", "work", ""}, "scratch\t1 window, running, not tracked\n:4"},
		{[]string{"untrack", ""}, "old\t1 window, saved 2h ago\nscratch\t1 window, running, not tracked\nwork\t2 windows, running\n:4"},
		{[]string{"resume", ""}, "old\t1 window, saved 2h ago\nwork\t1 window, saved just now, running\n:4"},
	}
	for _, tc := range cases {
		if got := complete(tc.args...); got != tc.want {
			t.Errorf("%q:\n got %q\nwant %q", tc.args, got, tc.want)
		}
	}
	var out bytes.Buffer
	root := newRoot(&app{in: strings.NewReader(""), out: &out, errOut: &out}, "test")
	root.SetOut(&out)
	root.SetArgs([]string{"__complete", "-L", ""})
	if err := root.Execute(); err != nil || !strings.Contains(out.String(), sock+"\ttmux server") {
		t.Errorf("sockets: %v %q", err, out.String())
	}
}

// socketDir is a directory for tmux sockets. t.TempDir is too deep on macOS,
// where a socket path can't be longer than 104 bytes.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "tr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestStamp(t *testing.T) {
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.Local)
	cases := map[time.Time]string{
		time.Date(2026, 12, 11, 1, 46, 56, 0, time.Local): "Dec 11 at 01:46:56",
		time.Date(2026, 3, 2, 14, 5, 9, 0, time.Local):    "Mar 2 at 14:05:09",
		time.Date(2025, 12, 31, 23, 59, 1, 0, time.Local): "Dec 31 2025 at 23:59:01",
	}
	for at, want := range cases {
		if got := stamp(at, now); got != want {
			t.Errorf("stamp(%v) = %q, want %q", at, got, want)
		}
	}
}

func TestForgetFromThePicker(t *testing.T) {
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	st := store.Store{Dir: filepath.Join(state, "default")}
	for _, name := range []string{"alpha", "beta"} {
		s := snapshot.Snapshot{Version: snapshot.Version, Session: name, SavedAt: time.Now(), Windows: []snapshot.Window{{Panes: []snapshot.Pane{{Cwd: "/"}}}}}
		if err := st.Save(s, 20); err != nil {
			t.Fatal(err)
		}
	}
	pick := func(keys string) string {
		t.Helper()
		var out bytes.Buffer
		a := &app{in: strings.NewReader(keys), out: &out, errOut: &out, interactive: true}
		root := newRoot(a, "test")
		root.SetArgs([]string{})
		if err := root.Execute(); err != nil {
			t.Fatalf("%q: %v\n%s", keys, err, out.String())
		}
		return out.String()
	}
	saved := func() []string {
		snaps, _ := st.List()
		var names []string
		for _, s := range snaps {
			names = append(names, s.Session)
		}
		return names
	}

	out := pick("xn\x1b")
	if !strings.Contains(out, "Forget alpha and its history?  y/n") || !slices.Equal(saved(), []string{"alpha", "beta"}) {
		t.Errorf("answering n: saved %v\n%q", saved(), out)
	}
	pick("jxy\x1b")
	if !slices.Equal(saved(), []string{"alpha"}) {
		t.Errorf("forgetting beta: saved %v", saved())
	}
	pick("xy")
	if len(saved()) != 0 {
		t.Errorf("forgetting the last one: saved %v", saved())
	}
}

func TestForgetFromThePickerWithTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	sock := "forget"
	tmux := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tmux", append([]string{"-L", sock}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
	}
	tmux("-f", "/dev/null", "new-session", "-d", "-s", "work")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	tmux("new-session", "-d", "-s", "web")
	run := func(keys string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		a := &app{in: strings.NewReader(keys), out: &out, errOut: &out, interactive: keys != ""}
		root := newRoot(a, "test")
		root.SetArgs(append([]string{"-L", sock}, args...))
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	run("", "save", "work", "web")
	st := store.Store{Dir: filepath.Join(state, sock)}
	web, _ := st.Load("web")
	web.Origin = "an older web"
	if err := st.Save(web, 20); err != nil {
		t.Fatal(err)
	}
	old := snapshot.Snapshot{Version: snapshot.Version, Session: "old", SavedAt: time.Now(), Windows: []snapshot.Window{{Panes: []snapshot.Pane{{Cwd: "/"}}}}}
	if err := st.Save(old, 20); err != nil {
		t.Fatal(err)
	}
	has := func(name string) bool {
		_, err := st.Load(name)
		return err == nil
	}

	out := run("jjxy\x1b")
	if !strings.Contains(out, "work is running; close it in tmux first") || !has("work") {
		t.Errorf("x on a running session: saved=%v\n%q", has("work"), out)
	}
	out = run("jxy\x1b")
	if !strings.Contains(out, "Forget the saved web? The running one stays.  y/n") || has("web") {
		t.Errorf("x on a saved session whose name is in use: saved=%v\n%q", has("web"), out)
	}
	if err := exec.Command("tmux", "-L", sock, "has-session", "-t", "=web").Run(); err != nil {
		t.Error("forgetting the saved web closed the running one")
	}
	run("xy\x1b")
	if has("old") {
		t.Error("x then y on a saved session left it saved")
	}

	tmux("new-session", "-d", "-s", "scratch")
	run("", "save", "scratch")
	if err := os.WriteFile(filepath.Join(state, "config.toml"), []byte(`ignore = ["scratch"]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out = run("xy\x1b")
	if !strings.Contains(out, "Forget scratch and its history?  y/n") || has("scratch") {
		t.Errorf("x on a running session that isn't tracked: saved=%v\n%q", has("scratch"), out)
	}
}

func TestForgetRefusesASaveThatChanged(t *testing.T) {
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	a := &app{in: strings.NewReader(""), out: &bytes.Buffer{}, errOut: &bytes.Buffer{}}
	a.store = store.Store{Dir: filepath.Join(state, "default")}
	shown := snapshot.Snapshot{Version: snapshot.Version, Session: "web", SavedAt: time.Now().Add(-time.Minute), Windows: []snapshot.Window{{Panes: []snapshot.Pane{{Cwd: "/"}}}}}
	if err := a.store.Save(shown, 20); err != nil {
		t.Fatal(err)
	}
	shown, _ = a.store.Load("web")
	newer := shown
	newer.SavedAt = time.Now()
	if err := a.store.Save(newer, 20); err != nil {
		t.Fatal(err)
	}
	if err := a.forgetSaved(shown); err == nil || !strings.Contains(err.Error(), "saved again") {
		t.Errorf("forgot a save that changed while the picker was open: %v", err)
	}
	if _, err := a.store.Load("web"); err != nil {
		t.Errorf("the newer save is gone: %v", err)
	}
	if err := a.forgetSaved(newer); err != nil {
		t.Fatal(err)
	}
	if err := a.forgetSaved(newer); err != nil {
		t.Errorf("forgetting something already gone: %v", err)
	}
}

func TestCompletionScriptIgnoresABrokenConfig(t *testing.T) {
	state := t.TempDir()
	cfgPath := filepath.Join(state, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("track = ["), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", cfgPath)
	for _, sh := range []string{"bash", "zsh", "fish"} {
		var out bytes.Buffer
		root := newRoot(&app{in: strings.NewReader(""), out: &out, errOut: &out}, "test")
		root.SetOut(&out)
		root.SetArgs([]string{"completion", sh})
		if err := root.Execute(); err != nil || !strings.Contains(out.String(), "tmuxresume") {
			t.Errorf("%s: %v\n%.200s", sh, err, out.String())
		}
	}
}

func TestClientSize(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\nprintf '/dev/pts/1\\t200\\t50\\n/dev/pts/3\\t80\\t24\\n'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	a := &app{tmux: tmux.Client{Bin: bin}}
	if w, h, err := a.clientSize("/dev/pts/3"); err != nil || w != 80 || h != 24 {
		t.Errorf("got %dx%d, %v", w, h, err)
	}
	if _, _, err := a.clientSize("/dev/pts/9"); err == nil {
		t.Error("found a client that isn't there")
	}
}

func TestPluginStartsTheWatcher(t *testing.T) {
	cases := map[string]bool{
		"set -g @plugin 'Dev-Bilaspure/tmuxresume'\n":          true,
		"  set-option -g @plugin \"Dev-Bilaspure/tmuxresume\"": true,
		"# set -g @plugin 'Dev-Bilaspure/tmuxresume'\n":        false,
		"set -g @plugin 'tmux-plugins/tmux-resurrect'\n":       false,
	}
	for conf, want := range cases {
		if got := startsWatcher(conf); got != want {
			t.Errorf("startsWatcher(%q) = %v", conf, got)
		}
	}
}

func TestInitLeavesAPluginSetupAlone(t *testing.T) {
	state := t.TempDir()
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	conf := filepath.Join(state, "tmux.conf")
	content := "set -g @plugin 'tmux-plugins/tpm'\nset -g @plugin 'Dev-Bilaspure/tmuxresume'\nrun '~/.tmux/plugins/tpm/tpm'\n"
	if err := os.WriteFile(conf, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	root := newRoot(&app{in: strings.NewReader(""), out: &out, errOut: &out}, "test")
	root.SetArgs([]string{"init", "--file", conf})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "loads the tmuxresume plugin, which starts the watcher") {
		t.Errorf("init said:\n%s", out.String())
	}
	if data, _ := os.ReadFile(conf); string(data) != content {
		t.Errorf("init edited a tmux.conf that loads the plugin:\n%s", data)
	}
}

func TestInitOffersAnotherPickerKey(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	t.Setenv("TMUX", "")
	sock := fmt.Sprintf("tmuxresume-initkey-%d", os.Getpid())
	tmux := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
	}
	tmux("new-session", "-d")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	if err := exec.Command("tmux", "-L", sock, "list-commands", "display-popup").Run(); err != nil {
		t.Skip("tmux has no popups")
	}
	tmux("bind-key", "-T", "prefix", "R", "display-message", "reloaded")
	tmux("bind-key", "-T", "prefix", "G", "display-message", "mine")

	for _, tc := range []struct {
		name, input string
		args        []string
		key, said   string
	}{
		{"suggested", "n\nn\n\n", nil, `key = "B"`, "Inside tmux, prefix + B opens them"},
		{"taken too", "n\nn\nG\n", nil, "", "prefix + G is taken too (display-message mine)"},
		{"unattended", "", []string{"--yes"}, "", "Choose a key for the picker under [picker]"},
	} {
		state := t.TempDir()
		t.Setenv("TMUXRESUME_HOME", state)
		t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
		conf := filepath.Join(state, "tmux.conf")
		if err := os.WriteFile(conf, []byte(watchLine+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		root := newRoot(&app{in: strings.NewReader(tc.input), out: &out, errOut: &out}, "test")
		root.SetArgs(append([]string{"-L", sock, "init", "--file", conf}, tc.args...))
		if err := root.Execute(); err != nil {
			t.Fatalf("%s: %v\n%s", tc.name, err, out.String())
		}
		said := out.String()
		if !strings.Contains(said, "prefix + R is already bound in tmux (display-message reloaded)") || !strings.Contains(said, tc.said) {
			t.Errorf("%s: init said:\n%s", tc.name, said)
		}
		data, _ := os.ReadFile(filepath.Join(state, "config.toml"))
		if got := regexp.MustCompile(`(?m)^key = `).MatchString(string(data)); got != (tc.key != "") || !strings.Contains(string(data), tc.key) {
			t.Errorf("%s: config is:\n%s", tc.name, data)
		}
	}
}

func TestBoundCommand(t *testing.T) {
	for binding, want := range map[string]string{
		"bind-key    -T prefix R source-file ~/.tmux.conf":     "source-file ~/.tmux.conf",
		"bind-key -r -T prefix R resize-pane -R 5":             "resize-pane -R 5",
		"bind-key    -T prefix R display-message \"hi there\"": "display-message \"hi there\"",
	} {
		if got := boundCommand(binding, "R"); got != want {
			t.Errorf("boundCommand(%q) = %q, want %q", binding, got, want)
		}
	}
}

func TestInitOffersToImportResurrect(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	saves := filepath.Join(home, ".tmux", "resurrect")
	data, err := os.ReadFile("../resurrect/testdata/last.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(saves, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saves, "last"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(state, "tmux.conf")
	if err := os.WriteFile(conf, []byte(watchLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initWith := func(input string) string {
		t.Helper()
		var out bytes.Buffer
		root := newRoot(&app{in: strings.NewReader(input), out: &out, errOut: &out}, "test")
		root.SetArgs([]string{"init", "--file", conf})
		if err := root.Execute(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String()
	}
	out := initWith("y\nn\nn\n")
	if !strings.Contains(out, "Import the 2 new sessions tmux-resurrect saved?") || !strings.Contains(out, "dev, ops, from its save on") || !strings.Contains(out, "Imported dev (3 windows)") {
		t.Errorf("first init:\n%s", out)
	}
	if out := initWith("n\nn\n"); strings.Contains(out, "tmux-resurrect") {
		t.Errorf("offered an import that was already done:\n%s", out)
	}
}

func TestInitAndDoctorWarnAboutContinuum(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", filepath.Join(state, "config.toml"))
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	conf := filepath.Join(home, ".tmux.conf")
	if err := os.WriteFile(conf, []byte("set -g @continuum-restore 'on'\n"+watchLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(input string, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		root := newRoot(&app{in: strings.NewReader(input), out: &out, errOut: &out}, "test")
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}
	out := run("y\nn\n", "init")
	if !strings.Contains(out, "tmux-continuum also restores sessions") || !strings.Contains(out, continuumClash) {
		t.Errorf("init turning restore on:\n%s", out)
	}
	if out := run("", "init", "--yes"); !strings.Contains(out, continuumClash) {
		t.Errorf("init with restore already on:\n%s", out)
	}
	if out := run("", "doctor"); !strings.Contains(out, "@continuum-restore is on too") {
		t.Errorf("doctor:\n%s", out)
	}
}

func TestInitWritesTheConfigTemplate(t *testing.T) {
	state := t.TempDir()
	cfgPath := filepath.Join(state, "config.toml")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", cfgPath)
	conf := filepath.Join(state, "tmux.conf")
	if err := os.WriteFile(conf, []byte(watchLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initWith := func(input string) string {
		t.Helper()
		var out bytes.Buffer
		root := newRoot(&app{in: strings.NewReader(input), out: &out, errOut: &out}, "test")
		root.SetArgs([]string{"init", "--file", conf})
		if err := root.Execute(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String()
	}
	if out := initWith("n\nn\n"); !strings.Contains(out, "Every setting is listed in "+cfgPath) {
		t.Errorf("init didn't say where the settings are:\n%s", out)
	}
	if data, _ := os.ReadFile(cfgPath); string(data) != config.Template {
		t.Errorf("config is:\n%s", data)
	}
	initWith("y\nn\n")
	data, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(data), "\non_start = true\n") || strings.Contains(string(data), "# on_start = false") || !strings.Contains(string(data), "# scrollback = 0") {
		t.Errorf("turning restore on gave:\n%s", data)
	}
}

func TestDoctorShowsTheConfigFile(t *testing.T) {
	state := t.TempDir()
	cfgPath := filepath.Join(state, "config.toml")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", cfgPath)
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	doctor := func() string {
		t.Helper()
		var out bytes.Buffer
		root := newRoot(&app{out: &out, errOut: &out}, "test")
		root.SetArgs([]string{"doctor"})
		if err := root.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if out := doctor(); !strings.Contains(out, "config     using defaults; `tmuxresume init` writes "+cfgPath) {
		t.Errorf("doctor without a config:\n%s", out)
	}
	if err := os.WriteFile(cfgPath, []byte("[picker]\nkey = \"T\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := doctor(); !strings.Contains(out, "config     "+cfgPath+"\n") {
		t.Errorf("doctor with a config:\n%s", out)
	}
}

func TestInitSaysWhatTheWatcherLineDoes(t *testing.T) {
	prompt := (&app{}).initPrompt("~/.tmux.conf", "")
	for _, want := range []string{"Add this line to ~/.tmux.conf?", "records your sessions whenever tmux starts", "does nothing on a machine without tmuxresume", watchLine} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q:\n%s", want, prompt)
		}
	}
}

func TestConfirmSpacesTheChoices(t *testing.T) {
	var out bytes.Buffer
	a := &app{in: strings.NewReader("\n\n"), out: &out}
	a.confirm("Go on?")
	a.confirm("Add this?\n\n  line\n\n")
	if want := "Go on? [y/N] Add this?\n\n  line\n\n[y/N] "; out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
}

func TestInitPointsOlderConfigsAtTheReadme(t *testing.T) {
	state := t.TempDir()
	cfgPath := filepath.Join(state, "config.toml")
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", socketDir(t))
	t.Setenv("TMUXRESUME_HOME", state)
	t.Setenv("TMUXRESUME_CONFIG", cfgPath)
	conf := filepath.Join(state, "tmux.conf")
	if err := os.WriteFile(conf, []byte(watchLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("[picker]\nkey = \"T\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	root := newRoot(&app{in: strings.NewReader(""), out: &out, errOut: &out}, "test")
	root.SetArgs([]string{"init", "--yes", "--file", conf})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if said := out.String(); !strings.Contains(said, "Your settings are in "+cfgPath+"; every setting is described at") || strings.Contains(said, "Every setting is listed") {
		t.Errorf("init said:\n%s", said)
	}
	if data, _ := os.ReadFile(cfgPath); string(data) != "[picker]\nkey = \"T\"\n" {
		t.Errorf("init changed an existing config:\n%s", data)
	}
}

func TestIdleWaitsForAPaneToStart(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	t.Setenv("TMUX", "")
	t.Setenv("TMUXRESUME_HOME", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")
	sock := fmt.Sprintf("tmuxresume-idle-%d", os.Getpid())
	tmux := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
	}
	tmux("new-session", "-d", "-s", "slow", "sleep 0.3; exec sh")
	tmux("new-session", "-d", "-s", "busy", "sleep 30")
	tmux("new-session", "-d", "-s", "split")
	tmux("split-window", "-t", "=split:")
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })

	a := &app{out: io.Discard, errOut: io.Discard}
	if err := a.setup(sock, ""); err != nil {
		t.Fatal(err)
	}
	if !a.idle("slow") {
		t.Error("a pane still on its way to a shell wasn't given time to get there")
	}
	if a.idle("busy") {
		t.Error("a pane running a command counted as idle")
	}
	start := time.Now()
	if a.idle("split") || time.Since(start) > settle/2 {
		t.Errorf("two panes took %v to rule out", time.Since(start))
	}
}
