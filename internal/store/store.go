package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

var (
	ErrNotFound = errors.New("no saved snapshot")
	errDamaged  = errors.New("damaged snapshot")
)

const (
	currentFile = "current.json"
	historyDir  = "history"
	stampFormat = "20060102T150405.000Z"
)

type Store struct {
	Dir   string
	Warnf func(format string, args ...any)
}

func DefaultRoot() (string, error) {
	if dir := os.Getenv("TMUXRESUME_HOME"); dir != "" {
		return dir, nil
	}
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "tmuxresume"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "tmuxresume"), nil
}

func (s Store) sessionDir(name string) string {
	return filepath.Join(s.Dir, "sessions", url.PathEscape(name))
}

func (s Store) Load(name string) (snapshot.Snapshot, error) {
	return s.load(s.sessionDir(name))
}

// load reads a session's snapshot, falling back to the newest readable one in
// its history when the current one is damaged.
func (s Store) load(dir string) (snapshot.Snapshot, error) {
	snap, err := read(filepath.Join(dir, currentFile))
	if !errors.Is(err, errDamaged) {
		return snap, err
	}
	history, _ := history(dir)
	if len(history) == 0 {
		return snap, err
	}
	if s.Warnf != nil {
		s.Warnf("%v; using the snapshot from %s instead", err, history[0].ID)
	}
	return history[0].Snapshot, nil
}

func (s Store) Save(snap snapshot.Snapshot, keep int) error {
	dir := s.sessionDir(snap.Session)
	if err := os.MkdirAll(filepath.Join(dir, historyDir), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := writeTemp(dir, append(data, '\n'))
	if err != nil {
		return err
	}
	defer os.Remove(tmp)

	current := filepath.Join(dir, currentFile)
	if info, err := os.Stat(current); err == nil {
		old := filepath.Join(dir, historyDir, info.ModTime().UTC().Format(stampFormat)+".json")
		if err := os.Rename(current, old); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, current); err != nil {
		return err
	}
	return s.prune(snap.Session, keep, time.Now())
}

func (s Store) List() ([]snapshot.Snapshot, error) {
	dirs, err := os.ReadDir(filepath.Join(s.Dir, "sessions"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snaps []snapshot.Snapshot
	for _, d := range dirs {
		snap, err := s.load(filepath.Join(s.Dir, "sessions", d.Name()))
		if err != nil {
			continue
		}
		snaps = append(snaps, snap)
	}
	slices.SortFunc(snaps, func(a, b snapshot.Snapshot) int { return strings.Compare(a.Session, b.Session) })
	return snaps, nil
}

type Entry struct {
	ID       string
	Snapshot snapshot.Snapshot
}

func (s Store) History(name string) ([]Entry, error) {
	return history(s.sessionDir(name))
}

func history(sessionDir string) ([]Entry, error) {
	dir := filepath.Join(sessionDir, historyDir)
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var entries []Entry
	for _, f := range slices.Backward(files) {
		id := strings.TrimSuffix(f.Name(), ".json")
		snap, err := read(filepath.Join(dir, f.Name()))
		if err != nil {
			continue
		}
		entries = append(entries, Entry{ID: id, Snapshot: snap})
	}
	return entries, nil
}

func (s Store) LoadHistory(name, id string) (snapshot.Snapshot, error) {
	if id == "" || strings.ContainsAny(id, `/\`) || strings.HasPrefix(id, ".") {
		return snapshot.Snapshot{}, fmt.Errorf("invalid snapshot id %q", id)
	}
	return read(filepath.Join(s.sessionDir(name), historyDir, id+".json"))
}

// prune keeps the newest keep snapshots, and of the older ones the last of
// each hour for a day and the last of each day for a week, so a busy hour
// doesn't push out yesterday.
func (s Store) prune(name string, keep int, now time.Time) error {
	dir := filepath.Join(s.sessionDir(name), historyDir)
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	covered := map[string]bool{}
	newer := 0
	for _, f := range slices.Backward(files) {
		at, err := time.Parse(stampFormat, strings.TrimSuffix(f.Name(), ".json"))
		if err != nil {
			continue
		}
		var period string
		switch age := now.Sub(at); {
		case age < 24*time.Hour:
			period = at.Local().Format("2006-01-02T15")
		case age < 7*24*time.Hour:
			period = at.Local().Format("2006-01-02")
		}
		newer++
		if newer <= keep || period != "" && !covered[period] {
			covered[period] = true
			continue
		}
		if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
			return err
		}
	}
	return nil
}

// NewServer records the id of the running tmux server and reports whether it
// differs from the last one recorded.
func (s Store) NewServer(id string) bool {
	path := filepath.Join(s.Dir, "server")
	if data, err := os.ReadFile(path); err == nil && string(data) == id {
		return false
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return false
	}
	return os.WriteFile(path, []byte(id), 0o600) == nil
}

const reopenedFile = "reopened"

// Reopened returns the windows and panes of a running session that were
// already reopened, so they aren't offered again.
func (s Store) Reopened(instance string) map[string]bool {
	ids := map[string]bool{}
	data, _ := os.ReadFile(filepath.Join(s.Dir, reopenedFile))
	for _, line := range strings.Split(string(data), "\n") {
		if in, id, ok := strings.Cut(line, " "); ok && in == instance {
			ids[id] = true
		}
	}
	return ids
}

func (s Store) MarkReopened(instance, id string) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, reopenedFile)
	data, _ := os.ReadFile(path)
	lines := append(strings.Split(strings.TrimSpace(string(data)), "\n"), instance+" "+id)
	lines = lines[max(len(lines)-200, 0):]
	tmp, err := writeTemp(s.Dir, []byte(strings.TrimSpace(strings.Join(lines, "\n"))+"\n"))
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s Store) Forget(name string) error {
	dir := s.sessionDir(name)
	if _, err := os.Stat(dir); err != nil {
		return ErrNotFound
	}
	return os.RemoveAll(dir)
}

func (s Store) Rename(from, to string) error {
	src, dst := s.sessionDir(from), s.sessionDir(to)
	if _, err := os.Stat(src); err != nil {
		return nil
	}
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return os.Rename(src, dst)
}

func read(path string) (snapshot.Snapshot, error) {
	var snap snapshot.Snapshot
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return snap, ErrNotFound
	}
	if err != nil {
		return snap, err
	}
	if err := json.Unmarshal(data, &snap); err != nil {
		return snap, fmt.Errorf("%w %s: %w", errDamaged, path, err)
	}
	if snap.Version > snapshot.Version {
		return snap, fmt.Errorf("%s was written by a newer tmuxresume (format v%d)", path, snap.Version)
	}
	return snap, nil
}

func writeTemp(dir string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
