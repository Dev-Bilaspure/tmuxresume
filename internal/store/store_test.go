package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

func snap(name, window string) snapshot.Snapshot {
	return snapshot.Snapshot{
		Version: snapshot.Version,
		Session: name,
		SavedAt: time.Now(),
		Windows: []snapshot.Window{{Index: 0, Name: window, Panes: []snapshot.Pane{{Cwd: "/"}}}},
	}
}

func TestSaveLoad(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if _, err := s.Load("dev"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	want := snap("dev/work", "editor")
	if err := s.Save(want, 5); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("dev/work")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(want) {
		t.Errorf("got %+v", got)
	}
	info, err := os.Stat(s.sessionDir("dev/work") + "/current.json")
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("current.json mode = %v, %v", info.Mode(), err)
	}
}

func TestHistoryRotatesAndPrunes(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for i, name := range []string{"a", "b", "c", "d"} {
		if err := s.Save(snap("dev", name), 2); err != nil {
			t.Fatal(err)
		}
		past := time.Now().Add(-30*24*time.Hour + time.Duration(i)*time.Minute)
		if err := os.Chtimes(s.sessionDir("dev")+"/current.json", past, past); err != nil {
			t.Fatal(err)
		}
	}
	h, err := s.History("dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 2 || h[0].Snapshot.Windows[0].Name != "c" || h[1].Snapshot.Windows[0].Name != "b" {
		t.Fatalf("unexpected history: %+v", h)
	}
	old, err := s.LoadHistory("dev", h[1].ID)
	if err != nil || old.Windows[0].Name != "b" {
		t.Errorf("LoadHistory = %+v, %v", old, err)
	}
	if _, err := s.LoadHistory("dev", "../../etc"); err == nil {
		t.Error("expected path traversal to be rejected")
	}
}

func TestPruneKeepsHourlyAndDaily(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	dir := filepath.Join(s.sessionDir("dev"), historyDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 12, 30, 0, 0, time.Local)
	ago := []time.Duration{
		1 * time.Minute, 2 * time.Minute, 3 * time.Minute,
		40 * time.Minute, 45 * time.Minute,
		3 * time.Hour, 3*time.Hour + 5*time.Minute,
		30 * time.Hour, 31 * time.Hour,
		6 * 24 * time.Hour,
		8 * 24 * time.Hour,
	}
	for _, d := range ago {
		name := now.Add(-d).UTC().Format(stampFormat) + ".json"
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.prune("dev", 2, now); err != nil {
		t.Fatal(err)
	}
	var got []string
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if at, err := time.Parse(stampFormat, strings.TrimSuffix(f.Name(), ".json")); err == nil {
			got = append(got, now.Sub(at).String())
		} else {
			got = append(got, f.Name())
		}
	}
	want := []string{"144h0m0s", "30h0m0s", "3h0m0s", "40m0s", "2m0s", "1m0s", "notes.json"}
	if !slices.Equal(got, want) {
		t.Errorf("kept %q, want %q", got, want)
	}
}

func TestLoadFallsBackWhenDamaged(t *testing.T) {
	var warnings []string
	s := Store{Dir: t.TempDir(), Warnf: func(f string, a ...any) { warnings = append(warnings, fmt.Sprintf(f, a...)) }}
	for _, name := range []string{"a", "b"} {
		if err := s.Save(snap("dev", name), 20); err != nil {
			t.Fatal(err)
		}
		past := time.Now().Add(-time.Hour)
		if err := os.Chtimes(filepath.Join(s.sessionDir("dev"), currentFile), past, past); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.sessionDir("dev"), currentFile), []byte(`{"session": "dev", "win`), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := s.Load("dev")
	if err != nil || got.Windows[0].Name != "a" {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "damaged") {
		t.Errorf("warnings = %q", warnings)
	}
	if snaps, err := s.List(); err != nil || len(snaps) != 1 {
		t.Errorf("List = %+v, %v", snaps, err)
	}

	if err := s.Save(snap("solo", "x"), 20); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.sessionDir("solo"), currentFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("solo"); !errors.Is(err, errDamaged) {
		t.Errorf("damaged with no history: %v", err)
	}
}

func TestListForgetRename(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if snaps, err := s.List(); err != nil || len(snaps) != 0 {
		t.Fatalf("empty store: %v, %v", snaps, err)
	}
	for _, name := range []string{"schema", "dev"} {
		if err := s.Save(snap(name, "w"), 5); err != nil {
			t.Fatal(err)
		}
	}
	snaps, _ := s.List()
	if len(snaps) != 2 || snaps[0].Session != "dev" {
		t.Fatalf("List = %+v", snaps)
	}
	if err := s.Rename("dev", "personal"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("personal"); err != nil {
		t.Error("renamed session missing")
	}
	if err := s.Forget("schema"); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget("schema"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second forget: %v", err)
	}
}

func TestLoadRejectsNewerFormat(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	future := snap("dev", "w")
	future.Version = snapshot.Version + 1
	if err := s.Save(future, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("dev"); err == nil {
		t.Error("expected error for newer format")
	}
}

func TestLock(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if s.WatcherRunning() {
		t.Fatal("no watcher should be running")
	}
	l, err := s.Lock(0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lock(0); !errors.Is(err, ErrLocked) {
		t.Errorf("second lock: %v", err)
	}
	if !s.WatcherRunning() {
		t.Error("watcher should be reported running")
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		l.Release()
	}()
	next, err := s.Lock(5 * time.Second)
	if err != nil {
		t.Fatalf("waiting for the watcher on its way out: %v", err)
	}
	next.Release()
	if s.WatcherRunning() {
		t.Error("lock not released")
	}
}

func TestRestoreLock(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if s.Restoring("dev") {
		t.Fatal("nothing is being restored")
	}
	l, err := s.LockRestore("dev", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Restoring("dev") || s.Restoring("other") {
		t.Error("restoring reported for the wrong session")
	}
	if _, err := s.LockRestore("dev", 200*time.Millisecond); !errors.Is(err, ErrLocked) {
		t.Errorf("second restore lock: %v", err)
	}

	go func() {
		time.Sleep(100 * time.Millisecond)
		l.Release()
	}()
	l2, err := s.LockRestore("dev", 5*time.Second)
	if err != nil {
		t.Fatalf("waiting restore did not get the lock: %v", err)
	}
	l2.Release()
	if s.Restoring("dev") {
		t.Error("lock not released")
	}
}

func TestNewServer(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "default")}
	if !s.NewServer("100-1") {
		t.Error("first server not reported as new")
	}
	if s.NewServer("100-1") {
		t.Error("same server reported as new twice")
	}
	if !s.NewServer("200-2") {
		t.Error("restarted server not reported as new")
	}
}

func TestReopened(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "default")}
	if got := s.Reopened("1-1$0"); len(got) != 0 {
		t.Fatalf("got %v before anything was reopened", got)
	}
	for _, id := range []string{"@3", "%7"} {
		if err := s.MarkReopened("1-1$0", id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.MarkReopened("1-1$2", "@3"); err != nil {
		t.Fatal(err)
	}
	if got := s.Reopened("1-1$0"); len(got) != 2 || !got["@3"] || !got["%7"] {
		t.Errorf("got %v", got)
	}
	if got := s.Reopened("1-1$2"); len(got) != 1 || !got["@3"] {
		t.Errorf("got %v", got)
	}
	for i := range 250 {
		if err := s.MarkReopened("2-2$0", fmt.Sprintf("%%%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Reopened("2-2$0"); len(got) != 200 || !got["%249"] || got["%49"] {
		t.Errorf("kept %d ids", len(got))
	}
}
