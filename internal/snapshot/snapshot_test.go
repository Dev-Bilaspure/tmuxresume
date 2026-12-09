package snapshot

import (
	"testing"
	"time"
)

func sample() Snapshot {
	return Snapshot{
		Version: Version,
		Session: "schema",
		SavedAt: time.Unix(100, 0),
		Windows: []Window{
			{Index: 1, Name: "auth", Panes: []Pane{
				{Index: 0, Cwd: "/work/auth", Program: Program{Kind: Claude, Claude: &ClaudeSession{ID: "a", Name: "auth-service"}}},
				{Index: 1, Cwd: "/work/auth", Program: Program{Kind: Shell}},
			}},
			{Index: 2, Name: "api", Panes: []Pane{
				{Index: 0, Cwd: "/work/api", Program: Program{Kind: Command, Command: []string{"npm", "run", "dev"}}},
			}},
		},
	}
}

func TestEqualIgnoresTimeAndHost(t *testing.T) {
	a, b := sample(), sample()
	b.SavedAt, b.Host = time.Unix(999, 0), "other"
	if !a.Equal(b) {
		t.Error("snapshots differing only in time and host should be equal")
	}
	b.Windows[0].Name = "renamed"
	if a.Equal(b) {
		t.Error("renamed window should not be equal")
	}
}

func TestCount(t *testing.T) {
	s := sample()
	if s.Count(Claude) != 1 || s.Count(Shell) != 1 || s.Count(Command) != 1 || len(s.Panes()) != 3 {
		t.Error("unexpected counts")
	}
}

func TestLoses(t *testing.T) {
	base := sample()

	grown := sample()
	grown.Windows = append(grown.Windows, Window{Index: 3, Panes: []Pane{{Program: Program{Kind: Shell}}}})
	if base.Loses(grown) {
		t.Error("adding a window is not a loss")
	}

	moved := sample()
	moved.Windows[1].Name, moved.Windows[0].Panes[1].Cwd = "server", "/tmp"
	if base.Loses(moved) {
		t.Error("renames and cwd changes are not a loss")
	}

	closed := sample()
	closed.Windows = closed.Windows[:1]
	if !base.Loses(closed) {
		t.Error("closing a window is a loss")
	}

	exited := sample()
	exited.Windows[0].Panes[0].Program = Program{Kind: Shell}
	if !base.Loses(exited) {
		t.Error("claude exiting is a loss")
	}

	cleared := sample()
	cleared.Windows[0].Panes[0].Program.Claude = &ClaudeSession{ID: "b"}
	if base.Loses(cleared) {
		t.Error("claude switching conversation is not a loss")
	}

	starting := sample()
	starting.Windows[0].Panes[0].Program = Program{Kind: Command, Command: []string{"bash", "claude"}}
	if starting.Loses(sample()) {
		t.Error("a command turning out to be claude is not a loss")
	}

	stopped := sample()
	stopped.Windows[1].Panes[0].Program = Program{Kind: Shell}
	if !base.Loses(stopped) {
		t.Error("a command exiting is a loss")
	}
}
