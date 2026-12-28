package capture

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/proc"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

const sessionID = "cf935f03-d89f-4570-a838-07eb766d3df5"

func procs() *proc.Table {
	argv := map[int][]string{
		21:  {"claude", "--model", "opus"},
		31:  {"npm", "run", "dev"},
		32:  {"node", "vite"},
		41:  {"caffeinate", "-i", "claude"},
		42:  {"claude", "--resume", sessionID},
		60:  {"htop"},
		70:  {"sh", "-c", "sleep 300"},
		71:  {"sleep", "300"},
		81:  {"bash"},
		82:  {"vim", "main.go"},
		91:  {"nix", "develop"},
		92:  {"bash", "--rcfile", "/tmp/nix-shell.rc"},
		100: {"sh", "-c", "bash"},
		101: {"bash"},
		102: {"nvim", "main.go"},
		110: {"nvim", "notes.md"},
		111: {"nvim", "--embed", "notes.md"},
		121: {"bash"},
		131: {"codex", "-m", "o3"},
		132: {"claude", "mcp", "serve"},
		141: {"claude", "-p", "summarize the diff"},
		150: {"/bin/bash", "./server.sh"},
		160: {"-sh"},
		77:  {"tmux: server (/tmp/tmux-501/default)"},
		170: {"tmux: server (/tmp/tmux-501/default)"},
		122: {"/opt/bin/typescript-language-server", "--stdio"},
		180: {"/usr/local/bin/tmuxresume", "start-pane", "--wait"},
		190: {"/opt/other/tmuxresume", "start-pane"},
		201: {"tmux", "-L", "fore", "-D"},
		203: {"claude", "--resume", sessionID},
		210: {"tmux", "-D"},
		211: {"claude", "--resume", sessionID},
		221: {"tmux", "attach", "-t", "plain"},
	}
	return proc.NewTable([]proc.Entry{
		{PID: 10, PPID: 1, Name: "-zsh"},
		{PID: 20, PPID: 1, Name: "zsh"},
		{PID: 21, PPID: 20, Name: "claude"},
		{PID: 22, PPID: 21, Name: "node"},
		{PID: 30, PPID: 1, Name: "zsh"},
		{PID: 31, PPID: 30, Name: "npm"},
		{PID: 32, PPID: 31, Name: "node"},
		{PID: 40, PPID: 1, Name: "bash"},
		{PID: 41, PPID: 40, Name: "caffeinate"},
		{PID: 42, PPID: 41, Name: "claude"},
		{PID: 50, PPID: 1, Name: "zsh"},
		{PID: 51, PPID: 50, Name: "sleep"},
		{PID: 60, PPID: 1, Name: "htop"},
		{PID: 70, PPID: 1, Name: "sh"},
		{PID: 71, PPID: 70, Name: "sleep"},
		{PID: 80, PPID: 1, Name: "zsh"},
		{PID: 81, PPID: 80, Name: "bash"},
		{PID: 82, PPID: 81, Name: "vim"},
		{PID: 90, PPID: 1, Name: "zsh"},
		{PID: 91, PPID: 90, Name: "nix"},
		{PID: 92, PPID: 91, Name: "bash"},
		{PID: 100, PPID: 1, Name: "sh"},
		{PID: 101, PPID: 100, Name: "bash"},
		{PID: 102, PPID: 101, Name: "nvim"},
		{PID: 110, PPID: 1, Name: "nvim"},
		{PID: 111, PPID: 110, Name: "nvim"},
		{PID: 120, PPID: 1, Name: "zsh"},
		{PID: 121, PPID: 120, Name: "bash"},
		{PID: 122, PPID: 121, Name: "typescript-lang"},
		{PID: 130, PPID: 1, Name: "zsh"},
		{PID: 131, PPID: 130, Name: "codex"},
		{PID: 132, PPID: 131, Name: "claude"},
		{PID: 140, PPID: 1, Name: "zsh"},
		{PID: 141, PPID: 140, Name: "claude"},
		{PID: 150, PPID: 1, Name: "bash"},
		{PID: 160, PPID: 1, Name: "tmux: server"},
		{PID: 77, PPID: 1, Name: "tmux: server"},
		{PID: 170, PPID: 77, Name: "tmux: server"},
		{PID: 180, PPID: 1, Name: "tmuxresume"},
		{PID: 190, PPID: 1, Name: "tmuxresume"},
		{PID: 200, PPID: 1, Name: "zsh"},
		{PID: 201, PPID: 200, Name: "tmux: server"},
		{PID: 202, PPID: 201, Name: "zsh"},
		{PID: 203, PPID: 202, Name: "claude"},
		{PID: 210, PPID: 1, Name: "tmux"},
		{PID: 211, PPID: 210, Name: "claude"},
		{PID: 220, PPID: 1, Name: "zsh"},
		{PID: 221, PPID: 220, Name: "tmux: client"},
	}, func(pid int) ([]string, error) { return argv[pid], nil })
}

func pane(window, index, pid int, command string) tmux.Pane {
	return tmux.Pane{
		Server: "1765340000-77", SessionID: "$1", SessionName: "schema",
		WindowID: fmt.Sprintf("@%d", window), WindowIndex: window, WindowName: "w", Layout: "l",
		PaneID: fmt.Sprintf("%%%d%d", window, index), PaneIndex: index, PID: pid, Path: "/pane", Command: command,
	}
}

func claudeWith(t *testing.T, pid int) agent.Agent {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions", "s.json")
	data := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"name":"auth-service","cwd":"/work/auth"}`, pid, sessionID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(dir, "projects", "-work-auth", sessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return agent.LoadClaude(dir)
}

func command(args ...string) snapshot.Program {
	return snapshot.Program{Kind: snapshot.Command, Command: args}
}

// environ gives the processes in procs the environment given here, and none
// that can be read to the rest.
type environ struct {
	*proc.Table
	env map[int]map[string]string
}

func (e environ) Getenv(pid int, key string) (string, bool) {
	env, ok := e.env[pid]
	return env[key], ok
}

func TestPrograms(t *testing.T) {
	c := Capturer{Procs: environ{procs(), map[int]map[string]string{221: {}}}, Agents: []agent.Agent{claudeWith(t, 21)}, Now: time.Unix(1, 0), Self: "/usr/local/bin/tmuxresume"}
	cases := []struct {
		name string
		pane tmux.Pane
		want snapshot.Program
		cwd  string
	}{
		{"idle shell", pane(1, 0, 10, "zsh"), snapshot.Program{Kind: snapshot.Shell}, "/pane"},
		{"claude from session file", pane(1, 1, 20, "claude"), snapshot.Program{Kind: snapshot.Agent, Agent: &snapshot.AgentSession{Tool: "claude", ID: sessionID, Name: "auth-service", Flags: []string{"--model", "opus"}}}, "/work/auth"},
		{"command", pane(2, 0, 30, "npm"), snapshot.Program{Kind: snapshot.Command, Command: []string{"npm", "run", "dev"}}, "/pane"},
		{"wrapped claude from argv", pane(3, 0, 40, "caffeinate"), snapshot.Program{Kind: snapshot.Agent, Agent: &snapshot.AgentSession{Tool: "claude", ID: sessionID}}, "/pane"},
		{"background job at prompt", pane(4, 0, 50, "zsh"), snapshot.Program{Kind: snapshot.Shell}, "/pane"},
		{"pane started with a command", pane(5, 0, 60, "htop"), snapshot.Program{Kind: snapshot.Command, Command: []string{"htop"}}, "/pane"},
		{"command under a non-exec sh -c", pane(6, 0, 70, "sh"), snapshot.Program{Kind: snapshot.Command, Command: []string{"sleep", "300"}}, "/pane"},
		{"program in a nested shell", pane(7, 0, 80, "vim"), command("vim", "main.go"), "/pane"},
		{"idle nested shell", pane(7, 0, 80, "bash"), command("bash"), "/pane"},
		{"idle shell opened by a command", pane(8, 0, 90, "bash"), command("nix", "develop"), "/pane"},
		{"program under a pane started as sh -c bash", pane(9, 0, 100, "nvim"), command("nvim", "main.go"), "/pane"},
		{"idle pane started as sh -c bash", pane(9, 0, 100, "bash"), snapshot.Program{Kind: snapshot.Shell}, "/pane"},
		{"pane started with a program that has children", pane(10, 0, 110, "nvim"), command("nvim", "notes.md"), "/pane"},
		{"pane started with a shell script", pane(12, 0, 150, "bash"), command("/bin/bash", "./server.sh"), "/pane"},
		{"long name cut short by Linux", pane(11, 0, 120, "typescript-language-server"), command("/opt/bin/typescript-language-server", "--stdio"), "/pane"},
		{"login shell still starting", pane(13, 0, 160, "tmux"), snapshot.Program{Kind: snapshot.Shell}, "/pane"},
		{"pane process not yet started", pane(14, 0, 170, "tmux"), snapshot.Program{Kind: snapshot.Shell}, "/pane"},
		{"restored pane waiting for its layout", pane(15, 0, 180, "tmuxresume"), snapshot.Program{Kind: snapshot.Shell}, "/pane"},
		{"another tmuxresume run by hand", pane(16, 0, 190, "tmuxresume"), command("/opt/other/tmuxresume", "start-pane"), "/pane"},
		{"tmux server in the foreground", pane(17, 0, 200, "tmux"), command("tmux", "-L", "fore", "-D"), "/pane"},
		{"pane started as a tmux server", pane(18, 0, 210, "tmux"), command("tmux", "-D"), "/pane"},
		{"tmux attached to another server", pane(19, 0, 220, "tmux"), command("tmux", "-L", "default", "attach", "-t", "plain"), "/pane"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := c.Sessions([]tmux.Pane{tc.pane})
			got := s[0].Snapshot.Windows[0].Panes[0]
			want := snapshot.Snapshot{Windows: []snapshot.Window{{Panes: []snapshot.Pane{{Program: tc.want}}}}}
			have := snapshot.Snapshot{Windows: []snapshot.Window{{Panes: []snapshot.Pane{{Program: got.Program}}}}}
			if !have.Equal(want) {
				t.Errorf("program = %+v, want %+v", got.Program, tc.want)
			}
			if got.Cwd != tc.cwd {
				t.Errorf("cwd = %s, want %s", got.Cwd, tc.cwd)
			}
		})
	}
}

func TestTmuxClientsKeepTheirServer(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  map[string]string
		want []string
	}{
		{"TMUX unset", []string{"tmux", "attach", "-t", "x"}, map[string]string{}, []string{"tmux", "-L", "default", "attach", "-t", "x"}},
		{"TMUX empty", []string{"/usr/bin/tmux", "-f", "/dev/null", "new"}, map[string]string{"TMUX": ""}, []string{"/usr/bin/tmux", "-L", "default", "-f", "/dev/null", "new"}},
		{"TMUX naming no socket", []string{"tmux", "attach"}, map[string]string{"TMUX": ",1,0"}, []string{"tmux", "-L", "default", "attach"}},
		{"TMUX naming another server", []string{"tmux", "attach"}, map[string]string{"TMUX": "/tmp/tmux-501/work,555,0"}, []string{"tmux", "-S", "/tmp/tmux-501/work", "attach"}},
		{"TMUX naming this server", []string{"tmux", "wait-for", "done"}, map[string]string{"TMUX": "/tmp/tmux-501/default,77,0"}, []string{"tmux", "wait-for", "done"}},
		{"-L", []string{"tmux", "-L", "work", "attach"}, map[string]string{}, []string{"tmux", "-L", "work", "attach"}},
		{"-S among other flags", []string{"tmux", "-2uS/tmp/pair", "attach"}, map[string]string{}, []string{"tmux", "-2uS/tmp/pair", "attach"}},
		{"-S after a file", []string{"tmux", "-f", "-x", "-S", "/tmp/pair"}, map[string]string{}, []string{"tmux", "-f", "-x", "-S", "/tmp/pair"}},
		{"-L as a command's flag", []string{"tmux", "-f", "/dev/null", "new", "-L"}, map[string]string{}, []string{"tmux", "-L", "default", "-f", "/dev/null", "new", "-L"}},
		{"environment hidden", []string{"tmux", "attach"}, nil, []string{"tmux", "attach"}},
		{"not tmux", []string{"ssh", "host"}, map[string]string{}, []string{"ssh", "host"}},
	}
	for _, tc := range cases {
		env := map[int]map[string]string{}
		if tc.env != nil {
			env[5] = tc.env
		}
		c := Capturer{Procs: environ{procs(), env}}
		if got := c.sameServer(5, pane(1, 0, 4, "tmux"), tc.args); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestProcessesSurviveALoop(t *testing.T) {
	procs := proc.NewTable([]proc.Entry{{PID: 2, PPID: 3, Name: "a"}, {PID: 3, PPID: 2, Name: "b"}}, func(int) ([]string, error) { return nil, nil })
	var pids []int
	for _, p := range (Capturer{Procs: procs}).processes(2) {
		pids = append(pids, p.PID)
	}
	if !slices.Equal(pids, []int{2, 3}) {
		t.Errorf("processes = %v", pids)
	}
}

func TestSessionsGroupsAndSorts(t *testing.T) {
	other := pane(1, 0, 10, "zsh")
	other.SessionID, other.SessionName, other.Group = "$2", "dev", "1765340000-77/dev"
	panes := []tmux.Pane{pane(2, 1, 10, "zsh"), pane(2, 0, 10, "zsh"), other, pane(1, 0, 10, "zsh")}

	sessions := Capturer{Procs: procs(), Host: "mac"}.Sessions(panes)
	if len(sessions) != 2 || sessions[0].Snapshot.Session != "schema" || sessions[1].ID != "$2" {
		t.Fatalf("unexpected sessions: %+v", sessions)
	}
	s := sessions[0].Snapshot
	var order []int
	for _, w := range s.Windows {
		order = append(order, w.Index)
		for _, p := range w.Panes {
			order = append(order, p.Index)
		}
	}
	if !slices.Equal(order, []int{1, 0, 2, 0, 1}) {
		t.Errorf("order = %v", order)
	}
	if s.Host != "mac" || s.Version != snapshot.Version || s.Instance != "1765340000-77$1" || s.Group != "" {
		t.Errorf("metadata not set: %+v", s)
	}
	if g := sessions[1].Snapshot.Group; g != "1765340000-77/dev" {
		t.Errorf("group = %q", g)
	}
	if w := s.Windows[1]; w.ID != "@2" || w.Panes[0].ID != "%20" || w.Panes[1].ID != "%21" {
		t.Errorf("ids not recorded: %+v", w)
	}
}

func TestSessionsSaveLinkedWindows(t *testing.T) {
	linked, alone := pane(1, 0, 10, "zsh"), pane(2, 0, 10, "zsh")
	linked.Link, linked.Linked = "1765340000-77/@1", true
	alone.Link = "1765340000-77/@2"
	other := linked
	other.SessionID, other.SessionName, other.WindowIndex = "$2", "dev", 5

	sessions := Capturer{Procs: procs()}.Sessions([]tmux.Pane{linked, alone, other})
	if len(sessions) != 2 {
		t.Fatalf("unexpected sessions: %+v", sessions)
	}
	schema, dev := sessions[0].Snapshot.Windows, sessions[1].Snapshot.Windows
	if schema[0].Link != "1765340000-77/@1" || schema[1].Link != "" {
		t.Errorf("schema's links: %q, %q", schema[0].Link, schema[1].Link)
	}
	if len(dev) != 1 || dev[0].Index != 5 || dev[0].Link != "1765340000-77/@1" {
		t.Errorf("dev's windows: %+v", dev)
	}
}

func TestSameProgram(t *testing.T) {
	cases := []struct {
		name, command string
		want          bool
	}{
		{"vim", "vim", true},
		{"vim", "nvim", false},
		{"typescript-lang", "typescript-language-server", true},
		{"typescript-language-server", "typescript-langu", true},
		{"typescript-lan", "typescript-language-server", false},
		{"typescript-lang", "typescript-linter-x", false},
	}
	for _, tc := range cases {
		if got := sameProgram(tc.name, tc.command); got != tc.want {
			t.Errorf("sameProgram(%q, %q) = %v", tc.name, tc.command, got)
		}
	}
}

func TestOutermostAgentWins(t *testing.T) {
	agents := []agent.Agent{claudeWith(t, 10), &agent.Codex{Dir: t.TempDir()}}
	c := Capturer{Procs: procs(), Agents: agents}
	cases := []struct {
		name string
		pane tmux.Pane
		want string
	}{
		{"codex running claude as a tool", pane(1, 0, 130, "codex"), "agent codex"},
		{"a one-off claude -p at the prompt", pane(1, 0, 140, "claude"), "command claude -p summarize the diff"},
		{"a session file left behind for a pid now used by a shell", pane(1, 0, 10, "zsh"), "shell "},
	}
	for _, tc := range cases {
		p := c.Sessions([]tmux.Pane{tc.pane})[0].Snapshot.Windows[0].Panes[0].Program
		got := string(p.Kind) + " " + strings.Join(p.Command, " ")
		if p.Agent != nil {
			got += p.Agent.Tool
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCommandsAsTyped(t *testing.T) {
	bin, venv, here := t.TempDir(), t.TempDir(), t.TempDir()
	script := func(path, interpreter string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!"+interpreter+"\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	pnpm := script(bin+"/pnpm", "/usr/bin/env node")
	aws := script(bin+"/aws", "/usr/bin/python3.12")
	tool := script(bin+"/tool", "/usr/bin/env python3")
	deploy := script(bin+"/deploy", "/bin/bash")
	flask := script(venv+"/flask", venv+"/python3")
	script(here+"/pnpm", "/usr/bin/env node")
	if err := os.Symlink(pnpm, bin+"/pnpm-link"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		path string
		cwd  string
		want []string
	}{
		{"pnpm under nvm", []string{"node", pnpm, "dev"}, bin, here, []string{"pnpm", "dev"}},
		{"a python tool", []string{"/usr/bin/python3.12", aws, "s3", "ls"}, bin, here, []string{"aws", "s3", "ls"}},
		{"a shell script", []string{"/bin/bash", deploy, "prod"}, bin, here, []string{"deploy", "prod"}},
		{"through a symlink on PATH", []string{"node", bin + "/pnpm-link", "dev"}, bin, here, []string{"pnpm-link", "dev"}},
		{"a virtualenv a new pane doesn't have", []string{venv + "/python3", flask, "run"}, bin, here, []string{venv + "/python3", flask, "run"}},
		{"an interpreter other than the script's", []string{"python3.12", tool, "x"}, bin, here, []string{"python3.12", tool, "x"}},
		{"the name finds another file first", []string{"node", pnpm, "dev"}, ".:" + bin, here, []string{"node", pnpm, "dev"}},
		{"a relative entry that finds it", []string{"node", "./pnpm"}, ".", here, []string{"pnpm"}},
		{"a relative script in an unknown directory", []string{"node", "./pnpm"}, ".", "", []string{"node", "./pnpm"}},
		{"no PATH", []string{"node", pnpm, "dev"}, "", here, []string{"node", pnpm, "dev"}},
		{"an option before the script", []string{"node", "--inspect", pnpm}, bin, here, []string{"node", "--inspect", pnpm}},
		{"not an interpreter", []string{"vim", pnpm}, bin, here, []string{"vim", pnpm}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			procs := proc.NewTable([]proc.Entry{{PID: 2, PPID: 1, Name: "zsh"}, {PID: 3, PPID: 2, Name: filepath.Base(tc.args[0])}},
				func(pid int) ([]string, error) {
					if pid == 3 {
						return tc.args, nil
					}
					return []string{"zsh"}, nil
				})
			p := tmux.Pane{SessionID: "$1", SessionName: "s", PaneID: "%1", PID: 2, Path: tc.cwd, Command: filepath.Base(tc.args[0])}
			got := Capturer{Procs: procs, Path: tc.path}.Sessions([]tmux.Pane{p})[0].Snapshot.Windows[0].Panes[0].Program.Command
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestMain lets the test binary stand in for an interpreter running a script.
func TestMain(m *testing.M) {
	if os.Getenv(fakeInterpreter) != "" {
		time.Sleep(30 * time.Second)
		return
	}
	os.Exit(m.Run())
}

const fakeInterpreter = "TMUXRESUME_FAKE_INTERPRETER"

func TestCommandAsTypedForARealProcess(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, bin := t.TempDir(), t.TempDir()
	node := filepath.Join(dir, "node")
	if err := os.Symlink(self, node); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(bin, "devserver")
	if err := os.WriteFile(script, []byte("#!"+node+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(script, "--port", "3000")
	cmd.Env = append(os.Environ(), fakeInterpreter+"=1", "PATH="+bin+":/usr/bin:/bin")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	var got []string
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		procs, err := proc.Load()
		if err != nil {
			t.Fatal(err)
		}
		p := tmux.Pane{SessionID: "$1", SessionName: "s", PaneID: "%1", PID: cmd.Process.Pid, Path: bin, Command: "node"}
		got = Capturer{Procs: procs, Path: bin + ":/usr/bin:/bin"}.Sessions([]tmux.Pane{p})[0].Snapshot.Windows[0].Panes[0].Program.Command
		if slices.Equal(got, []string{"devserver", "--port", "3000"}) {
			return
		}
	}
	t.Errorf("saved %q, want devserver --port 3000", got)
}
