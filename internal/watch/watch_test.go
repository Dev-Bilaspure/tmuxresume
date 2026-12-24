package watch

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/capture"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

func snap(name string, windows ...string) snapshot.Snapshot {
	s := snapshot.Snapshot{Version: snapshot.Version, Session: name, Origin: "100"}
	for i, w := range windows {
		s.Windows = append(s.Windows, snapshot.Window{Index: i, Name: w, Panes: []snapshot.Pane{{Program: snapshot.Program{Kind: snapshot.Shell}}}})
	}
	return s
}

func TestShouldCommit(t *testing.T) {
	grace := 15 * time.Second
	base := snap("dev", "a", "b")
	legacy := from("", snap("dev", "a", "b"))
	cases := []struct {
		name      string
		committed *snapshot.Snapshot
		observed  snapshot.Snapshot
		stable    time.Duration
		want      bool
	}{
		{"first sighting", nil, base, 0, true},
		{"unchanged", &base, snap("dev", "a", "b"), time.Hour, false},
		{"window added", &base, snap("dev", "a", "b", "c"), 0, true},
		{"window renamed", &base, snap("dev", "a", "z"), 0, true},
		{"window closed, fresh", &base, snap("dev", "a"), 5 * time.Second, false},
		{"window closed, settled", &base, snap("dev", "a"), grace, true},
		{"new session, smaller", &base, from("200", snap("dev", "a")), time.Hour, false},
		{"new session, larger", &base, from("200", snap("dev", "a", "b", "c")), 0, true},
		{"save from before origins, settled", &legacy, from("200", snap("dev", "a")), grace, true},
	}
	for _, tc := range cases {
		if got := ShouldCommit(tc.committed, tc.observed, tc.stable, grace); got != tc.want {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

type memStore struct {
	snaps     map[string]snapshot.Snapshot
	saves     int
	restoring map[string]bool
	restored  map[string]time.Time
}

func (m *memStore) Load(name string) (snapshot.Snapshot, error) {
	if s, ok := m.snaps[name]; ok {
		return s, nil
	}
	return snapshot.Snapshot{}, store.ErrNotFound
}

func (m *memStore) Save(s snapshot.Snapshot, _ int) error {
	m.snaps[s.Session] = s
	m.saves++
	return nil
}

func (m *memStore) Rename(from, to string) (bool, error) {
	s, ok := m.snaps[from]
	if _, taken := m.snaps[to]; !ok || taken {
		return false, nil
	}
	delete(m.snaps, from)
	s.Session = to
	m.snaps[to] = s
	return true, nil
}

func (m *memStore) RestoringSince(name string, t time.Time) bool {
	return m.restoring[name] || m.restored[name].After(t)
}

func (m *memStore) Saved(name string) bool {
	_, ok := m.snaps[name]
	return ok
}

type fakeTmux struct{ sessions []capture.Session }

func (f *fakeTmux) set(id string, s snapshot.Snapshot) {
	f.sessions = []capture.Session{{ID: id, Snapshot: s}}
}

func newWatcher(st *memStore, tm *fakeTmux) *Watcher {
	return &Watcher{
		Capture: func() ([]capture.Session, error) { return tm.sessions, nil },
		Store:   st,
		Tracks:  func(name string) bool { return name != "scratch" },
		Grace:   15 * time.Second,
		History: 5,
		Logf:    func(string, ...any) {},
	}
}

func TestShutdownTeardownIsNotSaved(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{"dev": snap("dev", "a", "b", "c")}}
	tm := &fakeTmux{}
	w := newWatcher(st, tm)
	start := time.Now()

	for i, windows := range [][]string{{"a", "b", "c"}, {"a", "b"}, {"a"}} {
		tm.set("$1", snap("dev", windows...))
		if err := w.Tick(start.Add(time.Duration(i) * 2 * time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(st.snaps["dev"].Windows); got != 3 || st.saves != 0 {
		t.Fatalf("teardown was saved: %d windows, %d saves", got, st.saves)
	}

	if err := w.Tick(start.Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := len(st.snaps["dev"].Windows); got != 1 {
		t.Errorf("settled close not saved: %d windows", got)
	}
}

func TestRestoreInProgressIsNotSaved(t *testing.T) {
	st := &memStore{
		snaps:     map[string]snapshot.Snapshot{"dev": snap("dev", "a", "b", "c")},
		restoring: map[string]bool{"dev": true},
	}
	tm := &fakeTmux{}
	w := newWatcher(st, tm)
	start := time.Now()

	tm.set("$1", snap("dev", "a"))
	for i := range 30 {
		_ = w.Tick(start.Add(time.Duration(i) * time.Second))
	}
	if st.saves != 0 {
		t.Fatalf("half-built session saved during restore")
	}

	st.restoring["dev"] = false
	done := start.Add(30 * time.Second)
	_ = w.Tick(done.Add(10 * time.Second))
	if st.saves != 0 {
		t.Fatalf("grace period did not restart when the restore finished")
	}
	_ = w.Tick(done.Add(20 * time.Second))
	if got := len(st.snaps["dev"].Windows); got != 1 {
		t.Errorf("settled state not saved after restore: %d windows", got)
	}
}

func TestRestoreEndingDuringCaptureIsNotSaved(t *testing.T) {
	st := &memStore{
		snaps:     map[string]snapshot.Snapshot{"dev": snap("dev", "a", "b")},
		restoring: map[string]bool{"dev": true},
		restored:  map[string]time.Time{},
	}
	w := newWatcher(st, &fakeTmux{})
	w.Capture = func() ([]capture.Session, error) {
		st.restoring["dev"], st.restored["dev"] = false, time.Now()
		return []capture.Session{{ID: "$1", Snapshot: snap("dev", "a", "b", "half-built")}}, nil
	}
	if err := w.Tick(time.Now()); err != nil {
		t.Fatal(err)
	}
	if st.saves != 0 {
		t.Errorf("saved what was captured while the restore was finishing: %+v", st.snaps["dev"])
	}
}

func TestGainsSaveImmediately(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{}}
	tm := &fakeTmux{}
	w := newWatcher(st, tm)
	now := time.Now()

	tm.set("$1", snap("dev", "a"))
	_ = w.Tick(now)
	tm.set("$1", snap("dev", "a", "b"))
	_ = w.Tick(now.Add(time.Second))
	if got := len(st.snaps["dev"].Windows); got != 2 || st.saves != 2 {
		t.Errorf("got %d windows after %d saves", got, st.saves)
	}

	_ = w.Tick(now.Add(2 * time.Second))
	if st.saves != 2 {
		t.Errorf("unchanged state was saved again")
	}
}

func TestLinkOutlivesTheOtherSessions(t *testing.T) {
	linked := snap("dev", "a", "b")
	linked.Instance, linked.Windows[1].ID, linked.Windows[1].Link = "1-1$1", "@2", "1-1/@2"
	st := &memStore{snaps: map[string]snapshot.Snapshot{"dev": linked}}
	tm := &fakeTmux{}
	w := newWatcher(st, tm)

	alone := snap("dev", "a", "b")
	alone.Instance, alone.Windows[1].ID = "1-1$1", "@2"
	tm.set("$1", alone)
	_ = w.Tick(time.Now())
	if st.saves != 0 || st.snaps["dev"].Windows[1].Link != "1-1/@2" {
		t.Errorf("the link was dropped: %d saves, %+v", st.saves, st.snaps["dev"].Windows)
	}
}

func TestUntrackedSessionsAreIgnored(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{}}
	tm := &fakeTmux{}
	tm.set("$9", snap("scratch", "a"))
	_ = newWatcher(st, tm).Tick(time.Now())
	if len(st.snaps) != 0 {
		t.Error("untracked session was saved")
	}
}

func TestRenameMovesRecord(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{}}
	tm := &fakeTmux{}
	w := newWatcher(st, tm)
	now := time.Now()

	tm.set("$1", snap("dev", "a"))
	_ = w.Tick(now)
	tm.set("$1", snap("personal", "a"))
	_ = w.Tick(now.Add(time.Second))

	if _, ok := st.snaps["dev"]; ok {
		t.Error("old name still stored")
	}
	if s, ok := st.snaps["personal"]; !ok || s.Session != "personal" {
		t.Errorf("renamed record missing: %+v", st.snaps)
	}
}

func from(origin string, s snapshot.Snapshot) snapshot.Snapshot {
	s.Origin = origin
	return s
}

func TestNewSessionWithSavedNameKeepsTheSave(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{"dev": snap("dev", "a", "b", "c")}}
	tm := &fakeTmux{}
	w := newWatcher(st, tm)
	start := time.Now()

	tm.set("$0", from("200", snap("dev", "a")))
	for i := range 60 {
		_ = w.Tick(start.Add(time.Duration(i) * time.Second))
	}
	if st.saves != 0 {
		t.Fatal("a new, smaller session overwrote the saved one")
	}

	tm.set("$0", from("200", snap("dev", "a", "b", "c", "d")))
	_ = w.Tick(start.Add(61 * time.Second))
	if got := st.snaps["dev"]; got.Origin != "200" || len(got.Windows) != 4 {
		t.Errorf("a new session that outgrew the save was not saved: %+v", got)
	}
}

func TestRenamingANewSessionLeavesTheSave(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{"dev": snap("dev", "a", "b")}}
	tm := &fakeTmux{}
	w := newWatcher(st, tm)
	now := time.Now()

	tm.set("$0", from("200", snap("dev", "a")))
	_ = w.Tick(now)
	tm.set("$0", from("200", snap("dev-old", "a")))
	_ = w.Tick(now.Add(time.Second))

	if got, ok := st.snaps["dev"]; !ok || len(got.Windows) != 2 {
		t.Errorf("saved dev moved away with the renamed session: %+v", st.snaps)
	}
}

func TestStopsWhenTheServerIsReplaced(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{}}
	work := snap("work", "a", "b")
	work.Instance = "100-1$0"
	tm := &fakeTmux{}
	tm.set("$0", work)
	w := newWatcher(st, tm)
	w.Server = "100-1"
	if err := w.Tick(time.Now()); err != nil {
		t.Fatal(err)
	}

	placeholder := snap("0", "a")
	placeholder.Instance = "200-2$0"
	tm.set("$0", placeholder)
	if err := w.Tick(time.Now()); !errors.Is(err, ErrServerGone) {
		t.Fatalf("got %v, want ErrServerGone", err)
	}
	if _, ok := st.snaps["work"]; !ok || len(st.snaps) != 1 {
		t.Errorf("the new server's session was taken for a rename of the old one: %v", st.snaps)
	}
	if err := w.Run(context.Background(), time.Millisecond); err != nil {
		t.Errorf("run: %v", err)
	}
}

func TestRecordSeesTrackedSessions(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{}, restoring: map[string]bool{"web": true}}
	tm := &fakeTmux{sessions: []capture.Session{
		{ID: "$1", Snapshot: snap("dev", "a")},
		{ID: "$2", Snapshot: snap("scratch", "a")},
		{ID: "$3", Snapshot: snap("web", "a")},
	}}
	w := newWatcher(st, tm)
	var recorded []string
	w.Record = func(s capture.Session, _ time.Time) { recorded = append(recorded, s.Snapshot.Session) }
	_ = w.Tick(time.Now())
	if !slices.Equal(recorded, []string{"dev"}) {
		t.Errorf("recorded %v; want only tracked sessions that aren't being restored", recorded)
	}
}

func TestRenamingOntoASavedNameKeepsBoth(t *testing.T) {
	web := snap("web", "a", "b", "c")
	web.Origin = "saved"
	st := &memStore{snaps: map[string]snapshot.Snapshot{"web": web}}
	tm := &fakeTmux{}
	w := newWatcher(st, tm)
	now := time.Now()

	notes := snap("notes", "a")
	notes.Origin = "new"
	tm.set("$5", notes)
	_ = w.Tick(now)
	notes.Session = "web"
	tm.set("$5", notes)
	for i := range 3 {
		_ = w.Tick(now.Add(time.Duration(i+1) * 20 * time.Second))
	}
	if got := st.snaps["web"]; got.Origin != "saved" || len(got.Windows) != 3 {
		t.Errorf("the saved web was replaced: %+v", got)
	}
	if _, ok := st.snaps["notes"]; !ok {
		t.Error("notes' save was lost")
	}
}

func TestForgottenSessionIsSavedAgain(t *testing.T) {
	st := &memStore{snaps: map[string]snapshot.Snapshot{}}
	tm := &fakeTmux{}
	tm.set("$1", snap("dev", "a", "b"))
	w := newWatcher(st, tm)
	now := time.Now()
	_ = w.Tick(now)
	delete(st.snaps, "dev")
	_ = w.Tick(now.Add(2 * time.Second))
	if _, ok := st.snaps["dev"]; !ok {
		t.Error("a running session whose save was forgotten wasn't saved again")
	}
}

func TestNewSessionIsSavedOnceTheOldSaveIsForgotten(t *testing.T) {
	old := snap("web", "a", "b", "c")
	old.Origin = "old"
	st := &memStore{snaps: map[string]snapshot.Snapshot{"web": old}}
	tm := &fakeTmux{}
	fresh := snap("web", "a")
	fresh.Origin = "new"
	tm.set("$2", fresh)
	w := newWatcher(st, tm)
	now := time.Now()
	_ = w.Tick(now)
	if st.snaps["web"].Origin != "old" {
		t.Fatal("the new web replaced the saved one")
	}
	delete(st.snaps, "web")
	_ = w.Tick(now.Add(2 * time.Second))
	if st.snaps["web"].Origin != "new" {
		t.Errorf("after forgetting the old save, the running web wasn't saved: %+v", st.snaps["web"])
	}
}

func TestStopsAtOnceWhenTheServerIsShuttingDown(t *testing.T) {
	w := newWatcher(&memStore{snaps: map[string]snapshot.Snapshot{}}, &fakeTmux{})
	w.Capture = func() ([]capture.Session, error) { return nil, tmux.ErrServerExiting }
	done := make(chan struct{})
	go func() {
		_ = w.Run(context.Background(), time.Hour)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("kept waiting on a server that is shutting down, which tmux 3.0 waits on in turn")
	}
}
