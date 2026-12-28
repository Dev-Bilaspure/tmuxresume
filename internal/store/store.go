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
	currentFile   = "current.json"
	historyDir    = "history"
	scrollbackDir = "scrollback"
	stampFormat   = "20060102T150405.000Z"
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

// Migrate moves the sessions an older tmuxresume kept in old to dir, unless
// dir has its own, and returns the directory to use. That stays old while a
// watcher started before the move still records there.
func Migrate(old, dir string) string {
	if exists(dir) || !exists(old) {
		return dir
	}
	if held(filepath.Join(old, "watch.lock")) {
		return old
	}
	if err := os.Rename(old, dir); err != nil && !exists(dir) {
		return old
	}
	return dir
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s Store) sessionDir(name string) string {
	escaped := url.PathEscape(name)
	if strings.Trim(escaped, ".") == "" {
		escaped = "%2E" + strings.ReplaceAll(escaped, ".", "%2E")
	}
	return filepath.Join(s.Dir, "sessions", escaped)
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
	older, _ := history(dir)
	if len(older) == 0 {
		return snap, err
	}
	if s.Warnf != nil {
		s.Warnf("%v; using the snapshot from %s instead", err, older[0].ID)
	}
	return older[0].Snapshot, nil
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
	if err := s.prune(snap.Session, keep, time.Now()); err != nil {
		return err
	}
	return s.pruneScrollback(dir, time.Now())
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

// ScrollbackPath is where the output of a pane is kept. Pane ids are only
// unique within a running session, so the session's instance is part of it.
func (s Store) ScrollbackPath(session, instance, pane string) string {
	return filepath.Join(s.sessionDir(session), scrollbackDir, url.PathEscape(instance+pane))
}

// SaveScrollback keeps the output of a pane, or removes it if there is none.
func (s Store) SaveScrollback(session, instance, pane string, text []byte) error {
	path := s.ScrollbackPath(session, instance, pane)
	if len(text) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := writeTemp(filepath.Dir(path), text)
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// DropScrollback deletes the output kept for every pane.
func (s Store) DropScrollback() error {
	dirs, _ := filepath.Glob(filepath.Join(s.Dir, "sessions", "*", scrollbackDir))
	var errs []error
	for _, d := range dirs {
		errs = append(errs, os.RemoveAll(d))
	}
	return errors.Join(errs...)
}

// pruneScrollback deletes the output of panes that no snapshot of the
// session has anymore. Output that is new is kept for an hour, since its
// pane may not have been saved yet.
func (s Store) pruneScrollback(sessionDir string, now time.Time) error {
	dir := filepath.Join(sessionDir, scrollbackDir)
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	kept := map[string]bool{}
	snaps := []snapshot.Snapshot{}
	if current, err := read(filepath.Join(sessionDir, currentFile)); err == nil {
		snaps = append(snaps, current)
	}
	entries, _ := history(sessionDir)
	for _, e := range entries {
		snaps = append(snaps, e.Snapshot)
	}
	for _, snap := range snaps {
		for _, p := range snap.Panes() {
			kept[url.PathEscape(snap.Instance+p.ID)] = true
		}
	}
	for _, f := range files {
		info, err := f.Info()
		if err != nil || kept[f.Name()] || now.Sub(info.ModTime()) < time.Hour {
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
// already reopened, so they aren't offered again, each with the id of the
// pane it came back as.
func (s Store) Reopened(instance string) map[string]string {
	ids := map[string]string{}
	data, _ := os.ReadFile(filepath.Join(s.Dir, reopenedFile))
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == instance {
			ids[f[1]] = strings.Join(f[2:], "")
		}
	}
	return ids
}

func (s Store) MarkReopened(instance, id, as string) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, reopenedFile)
	data, _ := os.ReadFile(path)
	lines := append(strings.Split(strings.TrimSpace(string(data)), "\n"), strings.TrimSpace(instance+" "+id+" "+as))
	lines = lines[max(len(lines)-200, 0):]
	tmp, err := writeTemp(s.Dir, []byte(strings.TrimSpace(strings.Join(lines, "\n"))+"\n"))
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Saved reports whether anything is saved for a session.
func (s Store) Saved(name string) bool {
	_, err := os.Stat(s.sessionDir(name))
	return err == nil
}

func (s Store) Forget(name string) error {
	dir := s.sessionDir(name)
	if _, err := os.Stat(dir); err != nil {
		return ErrNotFound
	}
	return os.RemoveAll(dir)
}

// Rename moves a session's saves to its new name and reports whether it did.
// It never replaces a session saved under the new name.
func (s Store) Rename(from, to string) (bool, error) {
	src, dst := s.sessionDir(from), s.sessionDir(to)
	if _, err := os.Stat(src); err != nil {
		return false, nil
	}
	if _, err := os.Stat(dst); err == nil {
		return false, nil
	}
	return true, os.Rename(src, dst)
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
