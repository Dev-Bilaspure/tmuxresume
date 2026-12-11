package scrollback

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/capture"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

type fakeTmux struct {
	calls  []string
	output map[string]string
}

func (f *fakeTmux) Run(args ...string) (string, error) {
	f.calls = append(f.calls, shell.Join(args))
	pane := args[slices.Index(args, "-t")+1]
	if slices.Contains(args, "-a") {
		return "$ vim notes.md", nil
	}
	return strings.TrimRight(f.output[pane], "\n"), nil
}

type fakeStore map[string]string

func (f fakeStore) SaveScrollback(session, instance, pane string, text []byte) error {
	f[session+" "+instance+" "+pane] = string(text)
	return nil
}

const instance = "1765340000-77$1"

func session(activity int64, panes ...tmux.Pane) capture.Session {
	s := capture.Session{Snapshot: snapshot.Snapshot{Session: "web", Instance: instance, Windows: []snapshot.Window{{}}}}
	for _, p := range panes {
		p.Activity = activity
		kind := snapshot.Shell
		switch p.Command {
		case "claude":
			kind = snapshot.Agent
		case "vim":
			kind = snapshot.Command
		}
		s.Panes = append(s.Panes, p)
		s.Snapshot.Windows[0].Panes = append(s.Snapshot.Windows[0].Panes, snapshot.Pane{ID: p.PaneID, Program: snapshot.Program{Kind: kind}})
	}
	return s
}

func TestRecord(t *testing.T) {
	f := &fakeTmux{output: map[string]string{"%1": "$ make test\nFAIL\n$ ", "%2": "claude output", "%3": "$ ls\nnotes.md\n"}}
	store := fakeStore{}
	r := &Recorder{Lines: 100, Gap: 5 * time.Second, Tmux: f, Store: store, Logf: t.Logf}
	start := time.Unix(1000, 0)
	panes := []tmux.Pane{
		{PaneID: "%1", CursorX: 2, CursorY: 3, Command: "zsh"},
		{PaneID: "%2", Command: "claude"},
		{PaneID: "%3", Command: "vim", Alternate: true, History: 40},
	}

	r.Record(session(990, panes...), start)
	want := fakeStore{
		"web " + instance + " %1": "$ make test\nFAIL\n",
		"web " + instance + " %3": "$ ls\nnotes.md\n$ vim notes.md\n",
	}
	if fmt.Sprint(store) != fmt.Sprint(want) {
		t.Errorf("saved %q", store)
	}
	wantCalls := []string{
		"capture-pane -p -e -J -t %1 -S -100 -E 3",
		"capture-pane -p -e -J -t %3 -S -100 -E -1",
		"capture-pane -p -e -J -a -t %3",
	}
	if !slices.Equal(f.calls, wantCalls) {
		t.Errorf("calls:\n%s", strings.Join(f.calls, "\n"))
	}

	f.calls = nil
	r.Record(session(1002, panes...), start.Add(3*time.Second))
	r.Record(session(990, panes...), start.Add(10*time.Second))
	if len(f.calls) != 0 {
		t.Errorf("read panes too soon, or with nothing new: %v", f.calls)
	}

	delete(store, "web "+instance+" %1")
	r.Record(session(1012, panes[0]), start.Add(20*time.Second))
	if len(f.calls) != 1 || len(store) != 1 {
		t.Errorf("unchanged output written again: calls %v, saved %q", f.calls, store)
	}

	f.output["%1"] = "$ make test\nok\n$ "
	r.Record(session(1025, panes[0]), start.Add(26*time.Second))
	if store["web "+instance+" %1"] != "$ make test\nok\n" {
		t.Errorf("new output not saved: %q", store)
	}

	r.Lines = 0
	f.calls = nil
	r.Record(session(2000, panes...), start.Add(time.Hour))
	if len(f.calls) != 0 {
		t.Errorf("read panes with scrollback off: %v", f.calls)
	}
}

func TestRecordForgetsClosedPanes(t *testing.T) {
	r := &Recorder{Lines: 10, Gap: time.Second, Tmux: &fakeTmux{}, Store: fakeStore{}, Logf: t.Logf}
	r.Record(session(1, tmux.Pane{PaneID: "%1"}, tmux.Pane{PaneID: "%2"}), time.Unix(10, 0))
	other := session(1, tmux.Pane{PaneID: "%1"})
	other.Snapshot.Instance = instance + "0"
	r.Record(other, time.Unix(10, 0))
	r.Record(session(1, tmux.Pane{PaneID: "%2"}), time.Unix(20, 0))
	if len(r.last) != 2 {
		t.Errorf("remembered %v", r.last)
	}
}

func TestTrim(t *testing.T) {
	cases := []struct {
		name  string
		out   string
		lines int
		want  string
	}{
		{"empty", "\n\n", 10, ""},
		{"blank lines at the end", "a\nb\n\n   \n", 10, "a\nb\n"},
		{"keeps the last lines", "1\n2\n3\n4\n", 2, "3\n4\n"},
		{"trailing spaces", "a   \nb\n", 10, "a\nb\n"},
		{"blank lines inside", "a\n\nb", 10, "a\n\nb\n"},
		{"colours reset", "\x1b[31mred\x1b[39m\n\x1b[0m\n", 10, "\x1b[31mred\x1b[39m\n\x1b[0m"},
	}
	for _, tc := range cases {
		if got := string(trim(tc.out, tc.lines)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestReadKeepsTheLastLineAboveAnEmptyCursorLine(t *testing.T) {
	f := &fakeTmux{output: map[string]string{"%1": "compiling\nready on :3000\n\n"}}
	store := fakeStore{}
	r := &Recorder{Lines: 10, Tmux: f, Store: store, Logf: t.Logf}
	r.Record(session(1, tmux.Pane{PaneID: "%1", CursorY: 2}), time.Unix(10, 0))
	if got := store["web "+instance+" %1"]; got != "compiling\nready on :3000\n" {
		t.Errorf("saved %q", got)
	}
	if f.calls[0] != "capture-pane -p -e -J -t %1 -S -10 -E 1" {
		t.Errorf("calls %v", f.calls)
	}
}

func TestReadSkipsHistoryThatIsNotThere(t *testing.T) {
	f := &fakeTmux{}
	r := &Recorder{Lines: 10, Tmux: f, Store: fakeStore{}, Logf: t.Logf}
	r.Record(session(1, tmux.Pane{PaneID: "%3", Command: "vim", Alternate: true}), time.Unix(10, 0))
	if !slices.Equal(f.calls, []string{"capture-pane -p -e -J -a -t %3"}) {
		t.Errorf("read the full-screen program's own screen: %v", f.calls)
	}
}
