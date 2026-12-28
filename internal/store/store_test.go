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
	if moved, err := s.Rename("dev", "personal"); err != nil || !moved {
		t.Fatal(moved, err)
	}
	if _, err := s.Load("personal"); err != nil {
		t.Error("renamed session missing")
	}
	if moved, err := s.Rename("personal", "schema"); err != nil || moved {
		t.Errorf("renamed onto a saved session: %v %v", moved, err)
	}
	if _, err := s.Load("personal"); err != nil {
		t.Error("session lost renaming it onto a saved name")
	}
	if moved, _ := s.Rename("nothing", "dev"); moved {
		t.Error("renamed a session that was never saved")
	}
	if err := s.Forget("schema"); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget("schema"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second forget: %v", err)
	}
}

func TestMigrate(t *testing.T) {
	root := t.TempDir()
	old, dir := filepath.Join(root, "pair"), filepath.Join(root, "pair-1a2b3c4d")
	saved := func(dir string) bool {
		_, err := Store{Dir: dir}.Load("dev")
		return err == nil
	}

	if got := Migrate(old, dir); got != dir || exists(dir) {
		t.Errorf("nothing to move: got %s", got)
	}
	if err := (Store{Dir: old}).Save(snap("dev", "editor"), 5); err != nil {
		t.Fatal(err)
	}
	l, err := Store{Dir: old}.Lock(0)
	if err != nil {
		t.Fatal(err)
	}
	if got := Migrate(old, dir); got != old || exists(dir) {
		t.Errorf("a watcher records in old: got %s", got)
	}
	l.Release()
	if got := Migrate(old, dir); got != dir || !saved(dir) || exists(old) {
		t.Errorf("moving: got %s", got)
	}

	if err := (Store{Dir: old}).Save(snap("dev", "other"), 5); err != nil {
		t.Fatal(err)
	}
	if got := Migrate(old, dir); got != dir || !saved(old) {
		t.Errorf("dir has sessions of its own: got %s", got)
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

func TestRestoringSince(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	before := time.Now()
	if s.RestoringSince("dev", before) {
		t.Fatal("never restored")
	}
	l, err := s.LockRestore("dev", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !s.RestoringSince("dev", time.Now().Add(time.Hour)) {
		t.Error("a restore under way doesn't count")
	}
	l.Release()
	if !s.RestoringSince("dev", before) {
		t.Error("a restore that ended since doesn't count")
	}
	if s.RestoringSince("dev", time.Now().Add(2*time.Second)) || s.RestoringSince("other", before) {
		t.Error("counted a restore from before, or of another session")
	}
}

func TestGroupLock(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	l, err := s.LockGroup("1765000000-7/main", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LockGroup("1765000000-7/main", 100*time.Millisecond); !errors.Is(err, ErrLocked) {
		t.Errorf("second lock on the group: %v", err)
	}
	other, err := s.LockGroup("1765000000-7/side", 0)
	if err != nil {
		t.Fatalf("another group: %v", err)
	}
	other.Release()
	if s.Restoring("groups") || s.Restoring("main") {
		t.Error("a group lock reads as a session being restored")
	}
	l.Release()
	if l, err = s.LockGroup("1765000000-7/main", 0); err != nil {
		t.Fatalf("after release: %v", err)
	}
	l.Release()
}

func TestLinksLock(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	l, err := s.LockLinks(0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.LockLinks(100 * time.Millisecond); !errors.Is(err, ErrLocked) {
		t.Errorf("second lock: %v", err)
	}
	if s.Restoring("links") {
		t.Error("the links lock reads as a session being restored")
	}
	l.Release()
	if l, err = s.LockLinks(0); err != nil {
		t.Fatalf("after release: %v", err)
	}
	l.Release()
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
	if err := s.MarkReopened("1-1$0", "@3", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkReopened("1-1$0", "%7", "%12"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkReopened("1-1$2", "@3", ""); err != nil {
		t.Fatal(err)
	}
	if got := s.Reopened("1-1$0"); len(got) != 2 || got["%7"] != "%12" || got["@3"] != "" {
		t.Errorf("got %v", got)
	}
	if got := s.Reopened("1-1$2"); len(got) != 1 {
		t.Errorf("got %v", got)
	}
	for i := range 250 {
		if err := s.MarkReopened("2-2$0", fmt.Sprintf("%%%d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Reopened("2-2$0"); len(got) != 200 {
		t.Errorf("kept %d ids", len(got))
	} else if _, ok := got["%49"]; ok {
		t.Error("kept the oldest ids")
	}
}

func TestScrollback(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	const instance = "1765340000-77$1"
	path := s.ScrollbackPath("dev/work", instance, "%3")
	if err := s.SaveScrollback("dev/work", instance, "%3", []byte("make test\nFAIL\n")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "make test\nFAIL\n" {
		t.Fatalf("read %q, %v", data, err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	if filepath.Dir(filepath.Dir(path)) != s.sessionDir("dev/work") || filepath.Base(path) != "1765340000-77$1%253" {
		t.Errorf("path %s", path)
	}
	if err := s.SaveScrollback("dev/work", instance, "%3", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("empty output left a file: %v", err)
	}
	if err := s.SaveScrollback("dev/work", instance, "%9", nil); err != nil {
		t.Errorf("removing output that was never saved: %v", err)
	}
}

func TestPruneScrollback(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	const instance = "1765340000-77$1"
	saved := snap("dev", "editor")
	saved.Instance = instance
	saved.Windows[0].Panes[0].ID = "%1"
	old := time.Now().Add(-2 * time.Hour)
	for _, pane := range []string{"%1", "%2", "%3"} {
		if err := s.SaveScrollback("dev", instance, pane, []byte(pane)); err != nil {
			t.Fatal(err)
		}
		if pane != "%3" {
			if err := os.Chtimes(s.ScrollbackPath("dev", instance, pane), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Save(saved, 5); err != nil {
		t.Fatal(err)
	}
	exists := func(pane string) bool {
		_, err := os.Stat(s.ScrollbackPath("dev", instance, pane))
		return err == nil
	}
	if !exists("%1") || exists("%2") || !exists("%3") {
		t.Errorf("kept %%1=%v %%2=%v %%3=%v; want the saved pane and the new one", exists("%1"), exists("%2"), exists("%3"))
	}

	saved.Windows[0].Panes[0].ID = "%4"
	if err := s.Save(saved, 5); err != nil {
		t.Fatal(err)
	}
	if !exists("%1") {
		t.Error("output of a pane still in history was deleted")
	}

	if _, err := s.Rename("dev", "web"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.ScrollbackPath("web", instance, "%1")); err != nil {
		t.Errorf("output did not follow the rename: %v", err)
	}
	if err := s.DropScrollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(s.ScrollbackPath("web", instance, "%1"))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("output left after dropping it: %v", err)
	}
	if _, err := s.Load("web"); err != nil {
		t.Errorf("dropping output touched the snapshot: %v", err)
	}
}

func TestDotNamesStayInsideTheStore(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "default")}
	if err := s.Save(snap("work", "w"), 5); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", ".", ".."} {
		if err := s.Forget(name); !errors.Is(err, ErrNotFound) {
			t.Errorf("forget %q: %v", name, err)
		}
	}
	if err := s.Save(snap("..", "w"), 5); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget(".."); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("work"); err != nil {
		t.Errorf("forgetting .. took other sessions with it: %v", err)
	}
}

func TestSaved(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if s.Saved("dev") {
		t.Fatal("nothing saved yet")
	}
	if err := s.Save(snap("dev", "w"), 5); err != nil {
		t.Fatal(err)
	}
	if !s.Saved("dev") {
		t.Error("saved session not reported")
	}
	if err := s.Forget("dev"); err != nil {
		t.Fatal(err)
	}
	if s.Saved("dev") {
		t.Error("forgotten session still reported")
	}
}
