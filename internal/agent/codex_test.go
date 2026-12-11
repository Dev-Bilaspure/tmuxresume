package agent

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

const (
	tmuxThread  = "01a25f91-fd42-77a2-92d4-2427b7ddcca9"
	otherDir    = "01a25f92-69bf-76f1-9a1c-9cb182555776"
	longThread  = "01a25f93-ef81-7fb0-bcea-527110cc0025"
	renamed     = "01a25fa8-23e6-7b21-bb4d-39e08124dd32"
	shortName   = "01a25fa9-0000-7000-8000-000000000001"
	unnamed     = "01a25fa9-0000-7000-8000-000000000002"
	codexBinary = "/usr/local/lib/node_modules/@openai/codex/node_modules/@openai/codex-linux-arm64/vendor/aarch64-unknown-linux-musl/bin/codex"
)

// codexHome lays out a Codex home the way Codex 0.175 writes it.
func codexHome(t *testing.T) string {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "session_index.jsonl"), strings.Join([]string{
		`{"id":"` + tmuxThread + `","thread_name":"explain tmux in one line","updated_at":"2026-12-10T10:48:57.866822221Z"}`,
		`{"id":"` + otherDir + `","thread_name":"explain tmux in one line","updated_at":"2026-12-10T10:59:00Z"}`,
		`{"id":"` + longThread + `","thread_name":"Please look through the whole repository, find every place…","updated_at":"2026-12-10T10:51:09.831665462Z"}`,
		`{"id":"` + renamed + `","thread_name":"first line of a pasted note second line here","updated_at":"2026-12-10T11:13:10.938238796Z"}`,
		`{"id":"` + renamed + `","thread_name":"auth refactor","updated_at":"2026-12-10T11:13:26.973136595Z"}`,
		`{"id":"` + shortName + `","thread_name":"auth","updated_at":"2026-12-10T12:00:00Z"}`,
		`{"id":"` + unnamed + `","thread_name":"","updated_at":"2026-12-10T12:30:00Z"}`,
	}, "\n")+"\n")
	for id, cwd := range map[string]string{tmuxThread: "/root/proj", otherDir: "/srv/other", longThread: "/tmp", renamed: "/root/proj", shortName: "/root/proj", unnamed: "/root/proj"} {
		meta := fmt.Sprintf(`{"timestamp":"2026-12-10T10:48:52.000Z","ordinal":0,"type":"session_meta","payload":{"session_id":%q,"id":%q,"cwd":%q,"originator":"codex-tui","cli_version":"0.175.0"}}`, id, id, cwd)
		write(t, filepath.Join(dir, "sessions", "2026", "12", "10", "rollout-2026-12-10T10-48-52-"+id+".jsonl"), meta+"\n")
	}
	return dir
}

func TestCodexRuns(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{codexBinary}, true},
		{[]string{"codex", "-m", "o3", "fix the flaky test"}, true},
		{[]string{"codex", "resume", tmuxThread}, true},
		{[]string{"node", "/usr/lib/node_modules/@openai/codex/bin/codex.js", "--search"}, true},
		{[]string{"/root/.codex/packages/app-server-daemon/releases/0.175.0/bin/codex", "app-server", "--listen", "unix://"}, false},
		{[]string{"codex", "exec", "say hi"}, false},
		{[]string{"codex", "-m", "exec"}, true},
		{[]string{"vim", "codex"}, false},
	}
	for _, tc := range cases {
		if got := (&Codex{}).Runs(tc.args); got != tc.want {
			t.Errorf("Runs(%q) = %v", tc.args, got)
		}
	}
}

func TestCodexFind(t *testing.T) {
	c := &Codex{Dir: codexHome(t)}
	proc := func(args ...string) []Process {
		return []Process{{PID: 2, Args: args}}
	}
	cases := []struct {
		name  string
		pane  Pane
		want  snapshot.AgentSession
		cwd   string
		found bool
	}{
		{
			"title names a thread",
			Pane{proc(codexBinary), "/root/proj", "explain tmux in one line | proj"},
			snapshot.AgentSession{Tool: "codex", ID: tmuxThread, Name: "explain tmux in one line"},
			"/root/proj", true,
		},
		{
			"same name elsewhere is newer",
			Pane{proc(codexBinary), "/srv/other", "explain tmux in one line | other"},
			snapshot.AgentSession{Tool: "codex", ID: otherDir, Name: "explain tmux in one line"},
			"/srv/other", true,
		},
		{
			"long name cut short in the title",
			Pane{proc(codexBinary), "/tmp", "Please look through the whole repository, fin... | tmp"},
			snapshot.AgentSession{Tool: "codex", ID: longThread, Name: "Please look through the whole repository, find every place…"},
			"/tmp", true,
		},
		{
			"renamed thread",
			Pane{proc(codexBinary, "-m", "o3"), "/root/proj", "auth refactor | proj"},
			snapshot.AgentSession{Tool: "codex", ID: renamed, Name: "auth refactor", Flags: []string{"-m", "o3"}},
			"/root/proj", true,
		},
		{
			"fresh codex",
			Pane{proc(codexBinary), "/root/proj", "proj"},
			snapshot.AgentSession{Tool: "codex", New: true},
			"", true,
		},
		{
			"titles off, resumed by id",
			Pane{proc("codex", "resume", longThread), "/tmp", "laptop.local"},
			snapshot.AgentSession{Tool: "codex", ID: longThread},
			"", true,
		},
		{
			"titles off",
			Pane{proc("codex"), "/tmp", "laptop.local"},
			snapshot.AgentSession{Tool: "codex"},
			"", true,
		},
	}
	for _, tc := range cases {
		s, cwd, ok := c.Find(tc.pane)
		if ok != tc.found || cwd != tc.cwd || s.Tool != tc.want.Tool || s.ID != tc.want.ID || s.Name != tc.want.Name || s.New != tc.want.New || !slices.Equal(s.Flags, tc.want.Flags) {
			t.Errorf("%s: got %+v %q %v", tc.name, s, cwd, ok)
		}
	}
}

func TestCodexResume(t *testing.T) {
	c := &Codex{Dir: codexHome(t)}
	cases := []struct {
		name string
		s    snapshot.AgentSession
		want []string
		note bool
	}{
		{
			"known thread",
			snapshot.AgentSession{Tool: "codex", ID: tmuxThread, Flags: []string{"-m", "o3", "--search"}},
			[]string{"codex", "resume", "-m", "o3", "--search", tmuxThread},
			false,
		},
		{
			"fresh",
			snapshot.AgentSession{Tool: "codex", New: true, Flags: []string{"--sandbox", "read-only"}},
			[]string{"codex", "--sandbox", "read-only"},
			false,
		},
		{"unknown thread", snapshot.AgentSession{Tool: "codex"}, []string{"codex", "resume"}, false},
		{
			"deleted thread",
			snapshot.AgentSession{Tool: "codex", ID: "01a25f99-0000-7000-8000-000000000000", Name: "gone"},
			[]string{"codex", "resume"},
			true,
		},
		{
			"tampered snapshot",
			snapshot.AgentSession{Tool: "codex", ID: "$(reboot)", Flags: []string{"exec", "--full-auto", "-m", "o3"}},
			[]string{"codex", "resume", "-m", "o3"},
			true,
		},
	}
	for _, tc := range cases {
		args, note := c.Resume(tc.s)
		if !slices.Equal(args, tc.want) || (note != "") != tc.note {
			t.Errorf("%s: got %q, note %q", tc.name, args, note)
		}
	}
}

func TestCodexPrefersAnExactName(t *testing.T) {
	c := &Codex{Dir: codexHome(t)}
	s, _, _ := c.Find(Pane{[]Process{{Args: []string{"codex"}}}, "/root/proj", "auth refactor | proj"})
	if s.ID != renamed {
		t.Errorf("got %s; want the thread named exactly %q over a newer %q", s.ID, "auth refactor", "auth")
	}
	s, _, _ = c.Find(Pane{[]Process{{Args: []string{"codex"}}}, "/root/proj", "auth | proj"})
	if s.ID != shortName {
		t.Errorf("got %s for %q", s.ID, "auth")
	}
}
