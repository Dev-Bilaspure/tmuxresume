package proc

import (
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestTable(t *testing.T) {
	tab := NewTable([]Entry{
		{PID: 1, PPID: 0, Name: "launchd"},
		{PID: 10, PPID: 1, Name: "-zsh"},
		{PID: 12, PPID: 10, Name: "/usr/local/bin/node"},
		{PID: 11, PPID: 10, Name: "sleep"},
		{PID: 20, PPID: 12, Name: "esbuild"},
	}, func(pid int) ([]string, error) {
		if pid == 12 {
			return []string{"node", "server.js"}, nil
		}
		return nil, errors.New("denied")
	})

	if got := tab.Children(10); !slices.Equal(got, []int{11, 12}) {
		t.Errorf("Children = %v", got)
	}
	if got := tab.Name(10); got != "zsh" {
		t.Errorf("Name = %q", got)
	}
	if got := tab.Args(12); !slices.Equal(got, []string{"node", "server.js"}) {
		t.Errorf("Args = %v", got)
	}
	if got := tab.Args(11); !slices.Equal(got, []string{"sleep"}) {
		t.Errorf("Args fallback = %v", got)
	}
}

func TestArgsOfARetitledProcess(t *testing.T) {
	spaced := filepath.Join(t.TempDir(), "My Tools", "run")
	if err := os.MkdirAll(filepath.Dir(spaced), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spaced, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ args, want []string }{
		"npm on macOS":           {[]string{"npm run dev", "", "", ""}, []string{"npm", "run", "dev"}},
		"npm on Linux":           {[]string{"npm run dev"}, []string{"npm", "run", "dev"}},
		"ordinary":               {[]string{"node", "server.js"}, []string{"node", "server.js"}},
		"an argument with space": {[]string{"git commit", "-m"}, []string{"git commit", "-m"}},
		"a path with spaces":     {[]string{spaced}, []string{spaced}},
	}
	for name, c := range cases {
		tab := NewTable([]Entry{{PID: 1, Name: "node"}}, func(int) ([]string, error) { return c.args, nil })
		if got := tab.Args(1); !slices.Equal(got, c.want) {
			t.Errorf("%s: Args = %q, want %q", name, got, c.want)
		}
	}
}

func TestParsePS(t *testing.T) {
	out := "    1     0 /sbin/launchd\n  540   1 /Applications/Some App.app/Contents/MacOS/Some App\njunk\n"
	got := parsePS(out)
	want := []Entry{
		{PID: 1, PPID: 0, Name: "/sbin/launchd"},
		{PID: 540, PPID: 1, Name: "/Applications/Some App.app/Contents/MacOS/Some App"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestParseProcArgs(t *testing.T) {
	var b []byte
	b = binary.LittleEndian.AppendUint32(b, 3)
	b = append(b, "/usr/local/bin/claude\x00\x00\x00\x00claude\x00--model\x00opus\x00HOME=/x\x00PATH=/bin\x00\x00ptr_munge=1\x00"...)
	args, env, err := parseProcArgs(b)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude", "--model", "opus"}; !slices.Equal(args, want) {
		t.Errorf("args %q", args)
	}
	if want := []string{"HOME=/x", "PATH=/bin"}; !slices.Equal(env, want) {
		t.Errorf("env %q", env)
	}
	if _, _, err := parseProcArgs([]byte{1}); err == nil {
		t.Error("expected error on short buffer")
	}
	huge := binary.LittleEndian.AppendUint32(nil, 0x7fffffff)
	if args, env, err := parseProcArgs(append(huge, "/bin/x\x00x\x00"...)); err != nil || !slices.Equal(args, []string{"x"}) || env != nil {
		t.Errorf("an absurd argument count: %q %q %v", args, env, err)
	}
}

func TestGetenv(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	cmd.Env = []string{"TMUX=", "PLACE=a=b"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	tab, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if _, ok := tab.Getenv(pid, "PLACE"); !ok && runtime.GOOS == "darwin" {
		t.Skip("this macOS hides other processes' environment")
	}
	cases := []struct {
		key, want string
		ok        bool
	}{
		{"PLACE", "a=b", true},
		{"TMUX", "", true},
		{"HOME", "", true},
	}
	for _, c := range cases {
		if got, ok := tab.Getenv(pid, c.key); got != c.want || ok != c.ok {
			t.Errorf("Getenv(%s) = %q, %v", c.key, got, ok)
		}
	}
	if _, ok := tab.Getenv(-1, "TMUX"); ok {
		t.Error("read the environment of a process that doesn't exist")
	}
}

func TestLoadFindsSelf(t *testing.T) {
	tab, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(tab.Children(os.Getppid()), os.Getpid()) {
		t.Error("own process missing from parent's children")
	}
	if len(tab.Args(os.Getpid())) == 0 {
		t.Error("no args for own process")
	}
}

func TestUnknownProcess(t *testing.T) {
	table := NewTable([]Entry{{PID: 2, PPID: 1, Name: "a"}}, func(int) ([]string, error) { return nil, nil })
	if table.Name(99) != "" || table.Args(99) != nil {
		t.Error("an unknown process has a name")
	}
}
