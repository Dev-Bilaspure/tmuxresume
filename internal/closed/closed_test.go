package closed

import (
	"slices"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

const instance = "1765340000-77$1"

func window(id, name string, panes ...string) snapshot.Window {
	w := snapshot.Window{ID: id, Name: name}
	for i, p := range panes {
		w.Panes = append(w.Panes, snapshot.Pane{ID: p, Index: i})
	}
	return w
}

func snap(at int64, windows ...snapshot.Window) snapshot.Snapshot {
	return snapshot.Snapshot{Session: "web", Instance: instance, SavedAt: time.Unix(at, 0), Windows: windows}
}

func openIn(ids ...string) func(string) bool {
	return func(id string) bool { return slices.Contains(ids, id) }
}

type found struct {
	id string
	at int64
}

func summary(items []Item) []found {
	var out []found
	for _, it := range items {
		at := int64(0)
		if !it.At.IsZero() {
			at = it.At.Unix()
		}
		out = append(out, found{it.ID(), at})
	}
	return out
}

func TestFind(t *testing.T) {
	editor := window("@1", "editor", "%1", "%2")
	cases := []struct {
		name  string
		saved []snapshot.Snapshot
		open  func(string) bool
		want  []found
	}{
		{
			name:  "nothing closed",
			saved: []snapshot.Snapshot{snap(30, editor)},
			open:  openIn("@1", "%1", "%2"),
		},
		{
			name:  "a window closed and saved",
			saved: []snapshot.Snapshot{snap(30, editor), snap(20, editor, window("@2", "api", "%3"))},
			open:  openIn("@1", "%1", "%2"),
			want:  []found{{"@2", 30}},
		},
		{
			name:  "closed but not saved yet",
			saved: []snapshot.Snapshot{snap(30, editor, window("@2", "api", "%3"))},
			open:  openIn("@1", "%1", "%2"),
			want:  []found{{"@2", 0}},
		},
		{
			name:  "a pane of an open window",
			saved: []snapshot.Snapshot{snap(30, window("@1", "editor", "%1")), snap(20, editor)},
			open:  openIn("@1", "%1"),
			want:  []found{{"%2", 30}},
		},
		{
			name:  "panes of a closed window come back with it",
			saved: []snapshot.Snapshot{snap(30), snap(20, editor)},
			open:  openIn(),
			want:  []found{{"@1", 30}},
		},
		{
			name:  "newest first, each once",
			saved: []snapshot.Snapshot{snap(40), snap(30, editor), snap(20, editor, window("@2", "api", "%3")), snap(10, editor, window("@2", "api", "%3"))},
			open:  openIn(),
			want:  []found{{"@1", 40}, {"@2", 30}},
		},
		{
			name:  "moved to another session",
			saved: []snapshot.Snapshot{snap(30, editor), snap(20, editor, window("@2", "api", "%3"))},
			open:  openIn("@1", "%1", "%2", "@2", "%3"),
		},
		{
			name: "from before tmux restarted or the session was rebuilt",
			saved: []snapshot.Snapshot{
				snap(30, editor),
				{Session: "web", Instance: "1765000000-12$1", SavedAt: time.Unix(20, 0), Windows: []snapshot.Window{editor, window("@2", "api", "%3")}},
			},
			open: openIn("@1", "%1", "%2"),
		},
		{
			name:  "saved without ids",
			saved: []snapshot.Snapshot{snap(30, editor), snap(20, editor, window("", "api", ""))},
			open:  openIn("@1", "%1", "%2"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := summary(Find("web", instance, tc.saved, tc.open))
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFindKeepsTheLatestState(t *testing.T) {
	older := window("@2", "api", "%3")
	newer := window("@2", "api", "%3", "%4")
	items := Find("web", instance, []snapshot.Snapshot{snap(30), snap(20, newer), snap(10, older)}, openIn())
	if len(items) != 1 || len(items[0].Window.Panes) != 2 || items[0].Pane != -1 || items[0].Session != "web" {
		t.Errorf("got %+v", items)
	}
}
