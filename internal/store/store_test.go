package store

import (
	"errors"
	"os"
	"path/filepath"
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
		past := time.Now().Add(time.Duration(i-10) * time.Minute)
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
	l, err := s.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lock(); !errors.Is(err, ErrLocked) {
		t.Errorf("second lock: %v", err)
	}
	if !s.WatcherRunning() {
		t.Error("watcher should be reported running")
	}
	l.Release()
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
