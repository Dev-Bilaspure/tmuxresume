package restore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

const id = "cf935f03-d89f-4570-a838-07eb766d3df5"

type fakeRunner struct {
	calls  []string
	base   string
	panes  int
	failOn string
}

func (f *fakeRunner) Run(args ...string) (string, error) {
	call := shell.Join(args)
	f.calls = append(f.calls, call)
	if f.failOn != "" && strings.HasPrefix(call, f.failOn) {
		return "", errors.New("boom")
	}
	pane := fmt.Sprintf("%%%d", f.panes)
	switch args[0] {
	case "new-session":
		f.panes++
		return f.base + tmux.Sep + pane, nil
	case "new-window":
		f.panes++
		t := args[slices.Index(args, "-t")+1]
		return t[strings.LastIndexByte(t, ':')+1:] + tmux.Sep + pane, nil
	case "split-window":
		f.panes++
		return pane, nil
	}
	return "", nil
}

func (f *fakeRunner) has(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(f.calls, w) {
			t.Errorf("missing call %q in:\n%s", w, strings.Join(f.calls, "\n"))
		}
	}
}

func schema() snapshot.Snapshot {
	return snapshot.Snapshot{
		Session: "schema",
		Origin:  "1765000000",
		Windows: []snapshot.Window{
			{Index: 1, Name: "auth", Layout: "b25d,200x50,0,0{100x50,0,0,0,99x50,101,0,1}", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/work/auth", Program: snapshot.Program{Kind: snapshot.Agent, Agent: &snapshot.AgentSession{Tool: "claude", ID: id, Name: "auth-service", Flags: []string{"--model", "opus"}}}},
				{Index: 1, Cwd: "/work/auth", Active: true, Program: snapshot.Program{Kind: snapshot.Shell}},
			}},
			{Index: 2, Name: "zsh", AutoRename: true, Active: true, Layout: "abcd,200x50,0,0,2", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/work/api", Program: snapshot.Program{Kind: snapshot.Command, Command: []string{"npm", "run", "dev"}}},
			}},
		},
	}
}

func exists(string) bool { return true }

func claude(t *testing.T, withTranscript bool) []agent.Agent {
	return []agent.Agent{agent.LoadClaude(claudeDir(t, withTranscript))}
}

func claudeDir(t *testing.T, withTranscript bool) string {
	t.Helper()
	dir := t.TempDir()
	if withTranscript {
		write(t, filepath.Join(dir, "projects", "-work-auth", id+".jsonl"), "")
	}
	return dir
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRestore(t *testing.T) {
	r := &fakeRunner{base: "0"}
	if err := Restore(r, schema(), Options{Agents: claude(t, true), DirExists: exists}); err != nil {
		t.Fatal(err)
	}
	r.has(t,
		"new-session -d -s schema -x 200 -y 50 -n auth -c /work/auth -P -F '#{window_index}"+tmux.Sep+"#{pane_id}'",
		"move-window -s =schema:0 -t =schema:1",
		"set-option -t =schema: @tmuxresume-origin 1765000000",
		"split-window -d -t %0 -c /work/auth -P -F '#{pane_id}'",
		"select-layout -t %0 'b25d,200x50,0,0{100x50,0,0,0,99x50,101,0,1}'",
		"send-keys -t %0 -l 'claude --resume "+id+" --model opus'",
		"send-keys -t %0 Enter",
		"select-pane -t %1",
		"new-window -d -t =schema:2 -c /work/api -P -F '#{window_index}"+tmux.Sep+"#{pane_id}'",
		"send-keys -t %2 -l 'npm run dev'",
		"select-window -t =schema:2",
	)
	if slices.Contains(r.calls, "send-keys -t %2 Enter") {
		t.Error("arbitrary command was executed instead of staged")
	}
}

func TestRestoreRestartsSafePrograms(t *testing.T) {
	command := func(args ...string) []snapshot.Pane {
		return []snapshot.Pane{{Cwd: "/work", Program: snapshot.Program{Kind: snapshot.Command, Command: args}}}
	}
	snap := snapshot.Snapshot{Session: "edit", Windows: []snapshot.Window{
		{Index: 0, Name: "code", Panes: command("nvim", "main.go")},
		{Index: 1, Name: "batch", Panes: command("vim", "-c", "wq", "main.go")},
	}}
	r := &fakeRunner{base: "0"}
	if err := Restore(r, snap, Options{DirExists: exists}); err != nil {
		t.Fatal(err)
	}
	r.has(t, "send-keys -t %0 -l 'nvim main.go'", "send-keys -t %0 Enter", "send-keys -t %1 -l 'vim -c wq main.go'")
	if slices.Contains(r.calls, "send-keys -t %1 Enter") {
		t.Error("ran a vim that runs commands on start")
	}
}

func TestRestoreOptions(t *testing.T) {
	r := &fakeRunner{base: "1"}
	var warnings []string
	err := Restore(r, schema(), Options{
		Name:      "copy",
		Home:      "/home/me",
		DirExists: func(p string) bool { return p != "/work/api" },
		Agents:    claude(t, false),
		Runs:      func(c string) bool { return c == "npm run dev" },
		Warnf:     func(f string, a ...any) { warnings = append(warnings, fmt.Sprintf(f, a...)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	r.has(t,
		"send-keys -t %0 -l 'claude --resume --model opus'",
		"new-window -d -t =copy:2 -c /home/me -P -F '#{window_index}"+tmux.Sep+"#{pane_id}'",
		"send-keys -t %2 Enter",
	)
	for _, c := range r.calls {
		if strings.HasPrefix(c, "move-window") {
			t.Error("moved a window already at the right index")
		}
	}
	if len(warnings) != 2 {
		t.Errorf("warnings = %q", warnings)
	}
}

func TestRestoreCleansUpOnFailure(t *testing.T) {
	r := &fakeRunner{base: "1", failOn: "new-window"}
	if err := Restore(r, schema(), Options{Agents: claude(t, true), DirExists: exists}); err == nil {
		t.Fatal("expected error")
	}
	if last := r.calls[len(r.calls)-1]; last != "kill-session -t =schema" {
		t.Errorf("last call = %q", last)
	}
}

func TestRestoreWaitsForPrompt(t *testing.T) {
	r := &promptRunner{fakeRunner: fakeRunner{base: "0"}, blank: 3}
	if err := Restore(r, schema(), Options{Agents: claude(t, true), DirExists: exists, PromptWait: time.Second}); err != nil {
		t.Fatal(err)
	}
	if r.checks < 4 {
		t.Errorf("checked the prompt %d times, expected to keep polling while the cursor sat at 0,0", r.checks)
	}

	stuck := &promptRunner{fakeRunner: fakeRunner{base: "0"}, blank: 1 << 30}
	start := time.Now()
	if err := Restore(stuck, schema(), Options{Agents: claude(t, true), DirExists: exists, PromptWait: 100 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Error("did not give up on a pane that never draws a prompt")
	}
	stuck.has(t, "send-keys -t %2 -l 'npm run dev'")
}

type promptRunner struct {
	fakeRunner
	blank  int
	checks int
}

func (p *promptRunner) Run(args ...string) (string, error) {
	if args[0] != "display-message" {
		return p.fakeRunner.Run(args...)
	}
	p.checks++
	if p.checks <= p.blank {
		return "0,0", nil
	}
	return "2,0", nil
}

func TestRestoreRefusesUnsafeOrUnknownPrograms(t *testing.T) {
	s := snapshot.Snapshot{Session: "odd", Windows: []snapshot.Window{{Index: 0, Name: "w", Panes: []snapshot.Pane{
		{Index: 0, Cwd: "/w", Program: snapshot.Program{Kind: snapshot.Command, Command: []string{"echo", "hi\nrm -rf ~"}}},
		{Index: 1, Cwd: "/w", Program: snapshot.Program{Kind: snapshot.Agent, Agent: &snapshot.AgentSession{Tool: "someday"}}},
	}}}}
	r := &fakeRunner{base: "0"}
	var warnings []string
	err := Restore(r, s, Options{
		Agents:    claude(t, true),
		DirExists: exists,
		Runs:      func(string) bool { return true },
		Warnf:     func(f string, a ...any) { warnings = append(warnings, fmt.Sprintf(f, a...)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r.calls {
		if strings.HasPrefix(c, "send-keys") {
			t.Errorf("typed into a pane: %s", c)
		}
	}
	if len(warnings) != 2 {
		t.Errorf("warnings = %q", warnings)
	}
}

func TestRestorePacesAgents(t *testing.T) {
	s := schema()
	s.Windows[1].Panes[0].Program = s.Windows[0].Panes[0].Program
	start := time.Now()
	if err := Restore(&fakeRunner{base: "0"}, s, Options{Agents: claude(t, true), DirExists: exists, Pace: 200 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 200*time.Millisecond {
		t.Error("second agent was not held back")
	}
}

func TestRestoreRejectsEmptySnapshot(t *testing.T) {
	if err := Restore(&fakeRunner{}, snapshot.Snapshot{Session: "x"}, Options{Agents: claude(t, true)}); err == nil {
		t.Error("expected error")
	}
}

func TestLayoutSize(t *testing.T) {
	layouts := []string{
		"b25d,200x50,0,0{100x50,0,0,0,99x50,101,0,1}",
		`{"V":2,"L":{"t":"h","w":200,"h":50,"x":0,"y":0,"c":[{"t":"p","w":100,"h":50,"x":0,"y":0,"i":0,"I":"%1"}]}}`,
	}
	for _, l := range layouts {
		if x, y, ok := layoutSize(l); !ok || x != "200" || y != "50" {
			t.Errorf("%s: got %s %s %v", l, x, y, ok)
		}
	}
	for _, bad := range []string{"", "nonsense", "a,bxc,0", "a,-5x10,0", "{", `{"V":2}`} {
		if _, _, ok := layoutSize(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}
