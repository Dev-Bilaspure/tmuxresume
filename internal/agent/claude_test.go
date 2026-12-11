package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

const id = "cf935f03-d89f-4570-a838-07eb766d3df5"

func TestRunning(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "sessions", "100.json"), `{"pid":100,"sessionId":"`+id+`","cwd":"/work","name":"auth-service","status":"busy"}`)
	write(t, filepath.Join(dir, "sessions", "101.json"), `{"pid":101,"sessionId":"not-a-uuid"}`)
	write(t, filepath.Join(dir, "sessions", "102.json"), `garbage`)
	write(t, filepath.Join(dir, "sessions", "103.json"), `{"pid":103,"sessionId":"`+id+`","name":"work-a1","nameSource":"derived"}`)

	got, err := RunningClaude(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]ClaudeSession{
		100: {PID: 100, ID: id, Name: "auth-service", Cwd: "/work"},
		103: {PID: 103, ID: id, NameSource: "derived"},
	}
	if len(got) != 2 || got[100] != want[100] || got[103] != want[103] {
		t.Errorf("got %+v", got)
	}
}

func TestRunningWithoutSessionsDir(t *testing.T) {
	got, err := RunningClaude(t.TempDir())
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestTranscriptExists(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "projects", "-work", id+".jsonl"), "{}")
	c := LoadClaude(dir)
	if !c.transcriptExists(id) {
		t.Error("transcript not found")
	}
	if c.transcriptExists("00000000-0000-0000-0000-000000000000") {
		t.Error("found missing transcript")
	}
	if c.transcriptExists("*") {
		t.Error("accepted glob as id")
	}
}

func TestClaudeRuns(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"claude"}, true},
		{[]string{"/Users/me/.local/bin/claude", "--model", "opus"}, true},
		{[]string{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"}, true},
		{[]string{"node", "/usr/local/bin/claude", "--resume"}, true},
		{[]string{"claude", "fix the flaky test"}, true},
		{[]string{"claude", "-p", "summarize this"}, false},
		{[]string{"claude", "--model", "opus", "--print", "hi"}, false},
		{[]string{"claude", "mcp", "serve"}, false},
		{[]string{"vim", "claude"}, false},
		{[]string{"node", "server.js"}, false},
		{nil, false},
	}
	for _, tc := range cases {
		if got := (&Claude{}).Runs(tc.args); got != tc.want {
			t.Errorf("Runs(%q) = %v", tc.args, got)
		}
	}
}

func TestSessionIDFromArgs(t *testing.T) {
	cases := map[string][]string{
		id: {"claude", "--resume", id},
		"": {"claude", "--resume", "my-session-name"},
	}
	for want, args := range cases {
		if got := sessionIDFromArgs(args); got != want {
			t.Errorf("%q: got %q, want %q", args, got, want)
		}
	}
	if got := sessionIDFromArgs([]string{"claude", "--session-id=" + id}); got != id {
		t.Errorf("--session-id= form: got %q", got)
	}
}

func TestCarriedFlags(t *testing.T) {
	args := []string{
		"claude", "--model", "opus", "-r", id, "--dangerously-skip-permissions", "--effort=high", "fix the bug", "--print",
		"--settings", `{"hooks":{}}`, "--mcp-config=./mcp.json", "--mcp-config= {\"mcpServers\":{}}",
	}
	got := carriedFlags(args)
	want := []string{"--model", "opus", "--dangerously-skip-permissions", "--effort=high", "--mcp-config=./mcp.json"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "sessions", "20.json"), `{"pid":20,"sessionId":"`+id+`","cwd":"/work","name":"auth-service"}`)
	write(t, filepath.Join(dir, "sessions", "50.json"), `{"pid":50,"sessionId":"00000000-0000-0000-0000-000000000000","cwd":"/work"}`)
	write(t, filepath.Join(dir, "projects", "-work", id+".jsonl"), "{}")
	c := LoadClaude(dir)

	s, cwd, ok := c.Find(Pane{Procs: []Process{{PID: 20, Args: []string{"claude", "--model", "opus"}}}})
	want := snapshot.AgentSession{Tool: "claude", ID: id, Name: "auth-service", Flags: []string{"--model", "opus"}}
	if !ok || cwd != "/work" || !reflect.DeepEqual(s, want) {
		t.Errorf("from session file: %+v %q %v", s, cwd, ok)
	}

	s, _, ok = c.Find(Pane{Procs: []Process{{PID: 31, Args: []string{"claude", "-r", id}}}})
	if !ok || s.ID != id {
		t.Errorf("from argv: %+v %v", s, ok)
	}

	s, _, ok = c.Find(Pane{Procs: []Process{{PID: 50, Args: []string{"claude"}}}})
	if !ok || !s.New {
		t.Errorf("claude without a conversation yet: %+v %v", s, ok)
	}

	write(t, filepath.Join(dir, "sessions", "60.json"), `{"pid":60,"sessionId":"`+id+`","cwd":"/work","kind":"sdk"}`)
	if s, _, _ := LoadClaude(dir).Find(Pane{Procs: []Process{{PID: 60, Args: []string{"claude"}}}}); s.ID != "" {
		t.Errorf("used the session file of a non-interactive claude: %+v", s)
	}
}

func TestResume(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "projects", "-work", id+".jsonl"), "{}")
	c := LoadClaude(dir)

	args, note := c.Resume(snapshot.AgentSession{Tool: "claude", ID: id, Flags: []string{"--model", "opus"}})
	if !slices.Equal(args, []string{"claude", "--resume", id, "--model", "opus"}) || note != "" {
		t.Errorf("got %q, %q", args, note)
	}

	args, note = c.Resume(snapshot.AgentSession{Tool: "claude", ID: "00000000-0000-0000-0000-000000000000", Name: "gone"})
	if !slices.Equal(args, []string{"claude", "--resume"}) || !strings.Contains(note, "gone") {
		t.Errorf("missing transcript: %q, %q", args, note)
	}

	args, note = c.Resume(snapshot.AgentSession{Tool: "claude", ID: "00000000-0000-0000-0000-000000000000", New: true, Flags: []string{"--model", "opus"}})
	if !slices.Equal(args, []string{"claude", "--model", "opus"}) || note != "" {
		t.Errorf("new conversation: %q, %q", args, note)
	}

	args, _ = c.Resume(snapshot.AgentSession{Tool: "claude", ID: "$(rm -rf ~)", Flags: []string{"--model", "opus", "--print", "-p", "--evil"}})
	if !slices.Equal(args, []string{"claude", "--resume", "--model", "opus"}) {
		t.Errorf("tampered snapshot: %q", args)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
