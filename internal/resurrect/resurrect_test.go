package resurrect

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

func TestParse(t *testing.T) {
	f, err := os.Open("testdata/last.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	at := time.Date(2026, 12, 11, 10, 30, 17, 0, time.UTC)
	agents := []agent.Agent{agent.LoadClaude(t.TempDir())}
	snaps, err := Parse(f, agents, at, "box")
	if err != nil {
		t.Fatal(err)
	}

	command := func(args ...string) snapshot.Program { return snapshot.Program{Kind: snapshot.Command, Command: args} }
	shell := snapshot.Program{Kind: snapshot.Shell}
	claude := snapshot.Program{Kind: snapshot.Agent, Agent: &snapshot.AgentSession{
		Tool: "claude", ID: "cf935f03-d89f-4570-a838-07eb766d3df5", Flags: []string{"--model", "opus"},
	}}
	want := []snapshot.Snapshot{
		{Version: snapshot.Version, Session: "dev", Host: "box", SavedAt: at, Windows: []snapshot.Window{
			{Index: 0, Name: "code", Layout: "033f,160x40,0,0{80x40,0,0,0,79x40,81,0,1}", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/home/tester/proj/my app", Program: command("vim", "notes.txt")},
				{Index: 1, Cwd: "/home/tester/proj", Active: true, Program: shell},
			}},
			{Index: 1, Name: "agent", Layout: "abff,160x40,0,0,2", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/home/tester/proj", Active: true, Program: claude},
			}},
			{Index: 2, Name: "bash", AutoRename: true, Active: true, Zoomed: true, Layout: "7cf2,160x40,0,0[160x20,0,0,3,160x19,0,21,4]", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/home/tester/notes", Program: shell},
				{Index: 1, Cwd: "/home/tester/notes", Active: true, Program: shell},
			}},
		}},
		{Version: snapshot.Version, Session: "ops", Host: "box", SavedAt: at, Windows: []snapshot.Window{
			{Index: 0, Name: "top", Layout: "b263,80x24,0,0,6", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/home/tester", Active: true, Program: command("top")},
			}},
			{Index: 1, Name: "logs here", Active: true, Layout: "b264,80x24,0,0,7", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/home/tester/notes", Active: true, Program: shell},
			}},
		}},
	}
	if len(snaps) != len(want) {
		t.Fatalf("got %d sessions", len(snaps))
	}
	for i := range want {
		if !snaps[i].Equal(want[i]) || snaps[i].Session != want[i].Session || !snaps[i].SavedAt.Equal(at) {
			t.Errorf("session %d:\ngot  %+v\nwant %+v", i, snaps[i], want[i])
		}
	}
}

func TestParseSavesFromBefore4(t *testing.T) {
	old := "pane\tdev\t0\t:zsh\t1\t:*Z\t2\t:/home/me\t1\tvim\t:vim x\nwindow\tdev\t0\t:zsh\t1\t:*Z\tlayout\n"
	snaps, err := Parse(strings.NewReader(old), nil, time.Now(), "")
	if err != nil {
		t.Fatal(err)
	}
	w := snaps[0].Windows[0]
	if p := w.Panes[0]; p.Index != 2 || p.Cwd != "/home/me" || !p.Active || !w.Zoomed || w.Name != "zsh" || !w.AutoRename {
		t.Errorf("got %+v", w)
	}
	if _, err := Parse(strings.NewReader("pane\tdev\t0\n"), nil, time.Now(), ""); err == nil {
		t.Error("parsed a short pane line")
	}
}

func TestExpandDir(t *testing.T) {
	home, _ := os.UserHomeDir()
	if got := ExpandDir("~/saves"); got != home+"/saves" {
		t.Errorf("got %q", got)
	}
	if got := ExpandDir("$HOME/saves"); got != home+"/saves" {
		t.Errorf("got %q", got)
	}
}
