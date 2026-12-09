package claude

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const id = "cf935f03-d89f-4570-a838-07eb766d3df5"

func TestRunning(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "sessions", "100.json"), `{"pid":100,"sessionId":"`+id+`","cwd":"/work","name":"auth-service","status":"busy"}`)
	write(t, filepath.Join(dir, "sessions", "101.json"), `{"pid":101,"sessionId":"not-a-uuid"}`)
	write(t, filepath.Join(dir, "sessions", "102.json"), `garbage`)

	got, err := Running(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]Session{100: {PID: 100, ID: id, Name: "auth-service", Cwd: "/work"}}
	if len(got) != 1 || got[100] != want[100] {
		t.Errorf("got %+v", got)
	}
}

func TestRunningWithoutSessionsDir(t *testing.T) {
	got, err := Running(t.TempDir())
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestTranscriptExists(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "projects", "-work", id+".jsonl"), "{}")
	if !TranscriptExists(dir, id) {
		t.Error("transcript not found")
	}
	if TranscriptExists(dir, "00000000-0000-0000-0000-000000000000") {
		t.Error("found missing transcript")
	}
	if TranscriptExists(dir, "*") {
		t.Error("accepted glob as id")
	}
}

func TestIsClaude(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{[]string{"claude"}, true},
		{[]string{"/Users/me/.local/bin/claude", "--model", "opus"}, true},
		{[]string{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"}, true},
		{[]string{"vim", "claude"}, false},
		{[]string{"node", "server.js"}, false},
		{nil, false},
	}
	for _, tc := range cases {
		if got := IsClaude(tc.args); got != tc.want {
			t.Errorf("IsClaude(%q) = %v", tc.args, got)
		}
	}
}

func TestSessionIDFromArgs(t *testing.T) {
	cases := map[string][]string{
		id: {"claude", "--resume", id},
		"": {"claude", "--resume", "my-session-name"},
	}
	for want, args := range cases {
		if got := SessionIDFromArgs(args); got != want {
			t.Errorf("%q: got %q, want %q", args, got, want)
		}
	}
	if got := SessionIDFromArgs([]string{"claude", "--session-id=" + id}); got != id {
		t.Errorf("--session-id= form: got %q", got)
	}
}

func TestCarriedFlags(t *testing.T) {
	args := []string{"claude", "--model", "opus", "-r", id, "--dangerously-skip-permissions", "--effort=high", "fix the bug", "--print"}
	got := CarriedFlags(args)
	want := []string{"--model", "opus", "--dangerously-skip-permissions", "--effort=high"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestResumeArgs(t *testing.T) {
	if got := ResumeArgs(id, []string{"--model", "opus"}); !slices.Equal(got, []string{"claude", "--resume", id, "--model", "opus"}) {
		t.Errorf("got %q", got)
	}
	if got := ResumeArgs("", nil); !slices.Equal(got, []string{"claude", "--resume"}) {
		t.Errorf("got %q", got)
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
