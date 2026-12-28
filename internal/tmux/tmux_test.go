package tmux

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func line(f ...string) string { return strings.Join(f, Sep) }

func TestParsePanes(t *testing.T) {
	out := line("1765340000-77", "$0", "work space", "", "1765350000", "", "", "@2", "", "1", "editor", "on", "c3a,200x50,0,0,1", "1", "0", "1765350100", "%3", "0", "1", "4242", "/home/me/my repo", "zsh", "claude | repo", "4", "7", "120", "1") + "\n"
	panes, err := ParsePanes(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(panes) != 1 {
		t.Fatalf("got %d panes", len(panes))
	}
	p := panes[0]
	if p.Server != "1765340000-77" || p.WindowID != "@2" || p.SessionName != "work space" || p.Origin != "1765350000" || p.WindowIndex != 1 || !p.AutoRename || p.PID != 4242 || p.Path != "/home/me/my repo" || p.Title != "claude | repo" || !p.PaneActive || p.Zoomed || p.Activity != 1765350100 || p.CursorX != 4 || p.CursorY != 7 || p.History != 120 || !p.Alternate {
		t.Errorf("unexpected pane: %+v", p)
	}
}

func TestParsePanesKeepsRestoredOrigin(t *testing.T) {
	out := line("1-1", "$4", "work", "1765000000", "1765350000", "", "", "@0", "", "0", "zsh", "on", "l", "1", "0", "1", "%9", "0", "1", "77", "/", "zsh", "host", "0", "0", "0", "0")
	panes, err := ParsePanes(out)
	if err != nil || panes[0].Origin != "1765000000" {
		t.Errorf("got %+v, %v", panes, err)
	}
}

func TestParsePanesSkipsBadLines(t *testing.T) {
	good := line("1-1", "$0", "s", "", "1", "", "", "@0", "", "0", "w", "1", "l", "1", "0", "1", "%1", "0", "1", "1", "/", "sh", "", "0", "0", "0", "0")
	bad := line("1-1", "$0", "s", "", "1", "", "", "@0", "", "x", "w", "1", "l", "1", "0", "1", "%2", "0", "1", "1", "/", "sh", "", "0", "0", "0", "0")
	panes, err := ParsePanes(strings.Join([]string{"only" + Sep + "two", bad, good, "/tmp/with\ttab"}, "\n"))
	if err != nil || len(panes) != 1 || panes[0].PaneID != "%1" {
		t.Errorf("got %+v, %v", panes, err)
	}
}

func TestParsePanesFindsGroups(t *testing.T) {
	pane := func(server, session, saved, group string) string {
		return line(server, session, session, "", "1", saved, group, "@0", "", "0", "w", "1", "l", "1", "0", "1", "%"+session, "0", "1", "1", "/", "sh", "", "0", "0", "0", "0")
	}
	cases := []struct {
		name  string
		lines []string
		want  []string
	}{
		{"not grouped", []string{pane("1-1", "a", "", "")}, []string{""}},
		{"grouped", []string{pane("1-1", "a", "", "a"), pane("1-1", "b", "", "a")}, []string{"1-1/a", "1-1/a"}},
		{"two groups", []string{pane("1-1", "a", "", "a"), pane("1-1", "b", "", "b")}, []string{"1-1/a", "1-1/b"}},
		{"rebuilt alone", []string{pane("1-1", "a", "9-9/x", "")}, []string{"9-9/x"}},
		{
			"rebuilt and joined",
			[]string{pane("1-1", "a", "9-9/x", "a"), pane("1-1", "b", "9-9/x", "a")},
			[]string{"9-9/x", "9-9/x"},
		},
		{
			"joined later by hand",
			[]string{pane("1-1", "a", "", "b"), pane("1-1", "b", "9-9/x", "b")},
			[]string{"9-9/x", "9-9/x"},
		},
		{
			"rebuilt twice",
			[]string{pane("1-1", "a", "9-9/y", "a"), pane("1-1", "b", "9-9/x", "a")},
			[]string{"9-9/x", "9-9/x"},
		},
	}
	for _, tc := range cases {
		panes, err := ParsePanes(strings.Join(tc.lines, "\n"))
		if err != nil || len(panes) != len(tc.want) {
			t.Fatalf("%s: got %+v, %v", tc.name, panes, err)
		}
		for i, p := range panes {
			if p.Group != tc.want[i] {
				t.Errorf("%s: %s is in %q, want %q", tc.name, p.SessionName, p.Group, tc.want[i])
			}
		}
	}
}

func TestParsePanesFindsLinks(t *testing.T) {
	pane := func(session, group, window, index, saved string) string {
		return line("1-1", session, session, "", "1", "", group, window, saved, index, "w", "1", "l", "1", "0", "1", "%"+session, "0", "1", "1", "/", "sh", "", "0", "0", "0", "0")
	}
	type link struct {
		id     string
		linked bool
	}
	cases := []struct {
		name  string
		lines []string
		want  []link
	}{
		{"alone", []string{pane("a", "", "@1", "1", "")}, []link{{"1-1/@1", false}}},
		{
			"linked",
			[]string{pane("a", "", "@1", "1", ""), pane("b", "", "@1", "5", "")},
			[]link{{"1-1/@1", true}, {"1-1/@1", true}},
		},
		{
			"shared by a group",
			[]string{pane("a", "a", "@1", "1", ""), pane("b", "a", "@1", "1", "")},
			[]link{{"1-1/@1", false}, {"1-1/@1", false}},
		},
		{
			"shared by a group and linked",
			[]string{pane("a", "a", "@1", "1", ""), pane("b", "a", "@1", "1", ""), pane("c", "", "@1", "3", "")},
			[]link{{"1-1/@1", true}, {"1-1/@1", true}, {"1-1/@1", true}},
		},
		{
			"twice in one session",
			[]string{pane("a", "", "@1", "1", ""), pane("a", "", "@1", "4", "")},
			[]link{{"1-1/@1", true}, {"1-1/@1", true}},
		},
		{
			"rebuilt",
			[]string{pane("a", "", "@1", "1", "9-9/@7"), pane("b", "", "@1", "2", "9-9/@7"), pane("b", "", "@2", "3", "")},
			[]link{{"9-9/@7", true}, {"9-9/@7", true}, {"1-1/@2", false}},
		},
		{
			"rebuilt and not linked yet",
			[]string{pane("a", "", "@1", "1", "9-9/@7")},
			[]link{{"9-9/@7", true}},
		},
	}
	for _, tc := range cases {
		panes, err := ParsePanes(strings.Join(tc.lines, "\n"))
		if err != nil || len(panes) != len(tc.want) {
			t.Fatalf("%s: got %+v, %v", tc.name, panes, err)
		}
		for i, p := range panes {
			if got := (link{p.Link, p.Linked}); got != tc.want[i] {
				t.Errorf("%s: %s:%d is %+v, want %+v", tc.name, p.SessionName, p.WindowIndex, got, tc.want[i])
			}
		}
	}
}

func TestLabel(t *testing.T) {
	cases := []struct {
		c    Client
		want string
	}{
		{Client{}, "default"},
		{Client{Name: "work"}, "work"},
		{Client{Socket: "/tmp/tmux-501/default"}, "default"},
	}
	for _, tc := range cases {
		if got := tc.c.Label(); got != tc.want {
			t.Errorf("%+v: got %s, want %s", tc.c, got, tc.want)
		}
	}
}

func TestKey(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMUX_TMPDIR", tmp)
	own := filepath.Join(tmp, "tmux-"+strconv.Itoa(os.Getuid()))
	a, b := filepath.Join(tmp, "a"), filepath.Join(tmp, "b")
	for _, dir := range []string{own, a, b} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for link, dir := range map[string]string{"own": own, "to-a": a} {
		if err := os.Symlink(dir, filepath.Join(tmp, link)); err != nil {
			t.Fatal(err)
		}
	}
	key := func(socket string) string { return Client{Socket: socket}.Key() }

	cases := []struct {
		c    Client
		want string
	}{
		{Client{}, "default"},
		{Client{Name: "work"}, "work"},
		{Client{Socket: filepath.Join(own, "work")}, "work"},
		{Client{Socket: filepath.Join(tmp, "own", "work")}, "work"},
	}
	for _, tc := range cases {
		if got := tc.c.Key(); got != tc.want {
			t.Errorf("%+v: got %s, want %s", tc.c, got, tc.want)
		}
	}

	pair := key(filepath.Join(a, "pair"))
	if !strings.HasPrefix(pair, "pair-") || pair == key(filepath.Join(b, "pair")) {
		t.Errorf("sockets named pair in two directories got %s and %s", pair, key(filepath.Join(b, "pair")))
	}
	if got := key(filepath.Join(tmp, "to-a", "pair")); got != pair {
		t.Errorf("through a symlink: got %s, want %s", got, pair)
	}
	t.Chdir(a)
	if got := key("pair"); got != pair {
		t.Errorf("a relative path: got %s, want %s", got, pair)
	}
	if got := key("/no/such/dir/pair"); got != key("/no/such/dir/pair") || got == pair {
		t.Errorf("a socket in a missing directory: got %s", got)
	}
}

func TestRunGivesUpOnAHungServer(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 10\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	c := Client{Bin: bin, Timeout: 100 * time.Millisecond}
	start := time.Now()
	_, err := c.Run("list-panes")
	if err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestRunRecognisesAServerThatIsGone(t *testing.T) {
	cases := map[string]bool{
		"no server running on /tmp/tmux-501/default":                      false,
		"error connecting to /tmp/tmux-501/x (No such file or directory)": false,
		"server exited unexpectedly":                                      true,
	}
	for msg, exiting := range cases {
		bin := filepath.Join(t.TempDir(), "tmux")
		if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '"+msg+"' >&2\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := Client{Bin: bin}.Run("list-panes")
		if !errors.Is(err, ErrNoServer) || errors.Is(err, ErrServerExiting) != exiting {
			t.Errorf("%q: got %v", msg, err)
		}
	}
}

func TestEscapesDollars(t *testing.T) {
	for version, want := range map[string]bool{
		"tmux 3.4":  true,
		"tmux 3.3a": false,
		"tmux 3.5a": false,
		"tmux 3.8":  false,
		"":          false,
	} {
		if got := escapesDollars(version); got != want {
			t.Errorf("escapesDollars(%q) = %v, want %v", version, got, want)
		}
	}
}

func TestUnescapeDollars(t *testing.T) {
	for printed, want := range map[string]string{
		`x\$y`:            `x$y`,
		`m\\$n`:           `m\$n`,
		`p\q`:             `p\q`,
		`/tmp/d\$ir`:      `/tmp/d$ir`,
		`exec \$SHELL -l`: `exec $SHELL -l`,
	} {
		if got := unescapeDollars(printed); got != want {
			t.Errorf("unescapeDollars(%q) = %q, want %q", printed, got, want)
		}
	}
}

func TestFormatsKeepDollarsInTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	dir := filepath.Join(t.TempDir(), "a$b")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	c := Client{Name: fmt.Sprintf("tmuxresume-dollar-%d", os.Getpid())}
	cmd := exec.Command("tmux", c.Args("-f", "/dev/null", "new-session", "-d", "-s", "s", "-c", dir)...)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("start tmux: %v: %s", err, out)
	}
	t.Cleanup(func() { _, _ = c.Run("kill-server") })
	if _, err := c.Run("set-option", "-g", "default-command", `exec $SHELL \$HOME`); err != nil {
		t.Fatal(err)
	}

	for format, want := range map[string]string{
		"#{default-command}":   `exec $SHELL \$HOME`,
		"#{pane_current_path}": dir,
	} {
		var got string
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			var err error
			if got, err = c.Run("display-message", "-p", "-t", "=s:", format); err != nil {
				t.Fatal(err)
			}
			if got == want || time.Now().After(deadline) {
				break
			}
		}
		if got != want {
			t.Errorf("%s = %q, want %q", format, got, want)
		}
	}
	if got, _ := c.Run("show-options", "-gqv", "default-command"); got != `exec $SHELL \$HOME` {
		t.Errorf("show-options default-command = %q", got)
	}
}

func TestPanesFindsGroupsInTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	c := Client{Name: fmt.Sprintf("tmuxresume-group-%d", os.Getpid())}
	cmd := exec.Command("tmux", c.Args("-f", "/dev/null", "new-session", "-d", "-s", "main")...)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("start tmux: %v: %s", err, out)
	}
	t.Cleanup(func() { _, _ = c.Run("kill-server") })
	for _, args := range [][]string{
		{"new-window", "-t", "=main:"},
		{"new-session", "-d", "-t", "=main", "-s", "side"},
		{"new-session", "-d", "-s", "solo"},
	} {
		if _, err := c.Run(args...); err != nil {
			t.Fatal(err)
		}
	}
	_, server, err := c.Server()
	if err != nil {
		t.Fatal(err)
	}
	groups := func() map[string]string {
		t.Helper()
		panes, err := c.Panes()
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, p := range panes {
			if g, ok := got[p.SessionName]; ok && g != p.Group {
				t.Errorf("%s has panes in %q and %q", p.SessionName, g, p.Group)
			}
			got[p.SessionName] = p.Group
		}
		return got
	}
	want := map[string]string{"main": server + "/main", "side": server + "/main", "solo": ""}
	if got := groups(); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	if _, err := c.Run("set-option", "-t", "=side:", GroupOption, "1-1$/saved"); err != nil {
		t.Fatal(err)
	}
	want["main"], want["side"] = "1-1$/saved", "1-1$/saved"
	if got := groups(); !maps.Equal(got, want) {
		t.Errorf("after rebuilding: got %v, want %v", got, want)
	}
}

func TestPanesFindsLinksInTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	c := Client{Name: fmt.Sprintf("tmuxresume-link-%d", os.Getpid())}
	cmd := exec.Command("tmux", c.Args("-f", "/dev/null", "new-session", "-d", "-s", "main")...)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("start tmux: %v: %s", err, out)
	}
	t.Cleanup(func() { _, _ = c.Run("kill-server") })
	for _, args := range [][]string{
		{"new-window", "-t", "=main:1"},
		{"new-session", "-d", "-t", "=main", "-s", "side"},
		{"new-session", "-d", "-s", "solo"},
		{"link-window", "-s", "=main:1", "-t", "=solo:7"},
	} {
		if _, err := c.Run(args...); err != nil {
			t.Fatal(err)
		}
	}
	_, server, err := c.Server()
	if err != nil {
		t.Fatal(err)
	}
	links := func() map[string]string {
		t.Helper()
		panes, err := c.Panes()
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, p := range panes {
			if p.Linked {
				got[fmt.Sprintf("%s:%d", p.SessionName, p.WindowIndex)] = p.Link
			}
		}
		return got
	}
	out, err := c.Run("display-message", "-p", "-t", "=main:1", "#{window_id}")
	if err != nil {
		t.Fatal(err)
	}
	id := server + "/" + out
	want := map[string]string{"main:1": id, "side:1": id, "solo:7": id}
	if got := links(); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	if _, err := c.Run("set-option", "-w", "-t", "=solo:7", LinkOption, "1-1$/@9"); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"main:1": "1-1$/@9", "side:1": "1-1$/@9", "solo:7": "1-1$/@9"}
	if got := links(); !maps.Equal(got, want) {
		t.Errorf("after rebuilding: got %v, want %v", got, want)
	}
}
