package snapshot

import (
	"encoding/json"
	"reflect"
	"slices"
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
				{Index: 0, Cwd: "/work/auth", Program: Program{Kind: Agent, Agent: &AgentSession{Tool: "claude", ID: "a", Name: "auth-service"}}},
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
	if s.Count(Agent) != 1 || s.Count(Shell) != 1 || s.Count(Command) != 1 || len(s.Panes()) != 3 {
		t.Error("unexpected counts")
	}
}

func TestLinked(t *testing.T) {
	s := sample()
	if s.Linked() {
		t.Error("a snapshot without links reads as linked")
	}
	s.Windows[1].Link = "1765000000-7/@2"
	if !s.Linked() {
		t.Error("a snapshot with a linked window doesn't read as linked")
	}
}

func TestKeepLinks(t *testing.T) {
	prev := sample()
	prev.Instance = "1-1$0"
	prev.Windows[0].ID, prev.Windows[0].Link = "@1", "1-1/@1"
	prev.Windows[1].ID = "@2"
	link := func(s Snapshot) []string {
		var links []string
		for _, w := range s.Windows {
			links = append(links, w.Link)
		}
		return links
	}
	cases := []struct {
		name string
		next func(s *Snapshot)
		want []string
	}{
		{"same windows", func(*Snapshot) {}, []string{"1-1/@1", ""}},
		{"linked now", func(s *Snapshot) { s.Windows[1].Link = "1-1/@2" }, []string{"1-1/@1", "1-1/@2"}},
		{"window closed", func(s *Snapshot) { s.Windows = s.Windows[1:] }, []string{""}},
		{"other window at the index", func(s *Snapshot) { s.Windows[0].ID = "@3" }, []string{"", ""}},
		{"another run of the session", func(s *Snapshot) { s.Instance = "1-1$5" }, []string{"", ""}},
	}
	for _, tc := range cases {
		next := sample()
		next.Instance = "1-1$0"
		next.Windows[0].ID, next.Windows[1].ID = "@1", "@2"
		tc.next(&next)
		got := next.KeepLinks(prev)
		if !slices.Equal(link(got), tc.want) {
			t.Errorf("%s: links %q, want %q", tc.name, link(got), tc.want)
		}
		if tc.name == "same windows" && next.Windows[0].Link != "" {
			t.Error("KeepLinks changed the snapshot it was given")
		}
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
	cleared.Windows[0].Panes[0].Program.Agent = &AgentSession{Tool: "claude", ID: "b"}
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

func TestReadsFormat1(t *testing.T) {
	v1 := `{"version":1,"session":"dev","windows":[{"index":0,"name":"a","layout":"","panes":[
		{"index":0,"cwd":"/w","program":{"kind":"claude","claude":{"id":"abc","name":"auth","flags":["--verbose"]}}},
		{"index":1,"cwd":"/w","program":{"kind":"claude"}},
		{"index":2,"cwd":"/w","program":{"kind":"command","command":["htop"]}}]}]}`
	var s Snapshot
	if err := json.Unmarshal([]byte(v1), &s); err != nil {
		t.Fatal(err)
	}
	panes := s.Panes()
	want := AgentSession{Tool: "claude", ID: "abc", Name: "auth", Flags: []string{"--verbose"}}
	if panes[0].Program.Kind != Agent || !reflect.DeepEqual(*panes[0].Program.Agent, want) {
		t.Errorf("claude pane: %+v", panes[0].Program)
	}
	if p := panes[1].Program; p.Kind != Agent || p.Agent == nil || p.Agent.Tool != "claude" {
		t.Errorf("claude pane without a session: %+v", p)
	}
	if p := panes[2].Program; p.Kind != Command || p.Agent != nil {
		t.Errorf("command pane: %+v", p)
	}

	data, _ := json.Marshal(s)
	var again Snapshot
	if err := json.Unmarshal(data, &again); err != nil || !again.Equal(s) {
		t.Errorf("round trip changed the snapshot: %s", data)
	}
}
