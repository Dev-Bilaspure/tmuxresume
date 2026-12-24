package watch

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/capture"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

type Store interface {
	Load(name string) (snapshot.Snapshot, error)
	Save(s snapshot.Snapshot, keep int) error
	Rename(from, to string) (bool, error)
	RestoringSince(name string, t time.Time) bool
	Saved(name string) bool
}

// ErrServerGone means another tmux server now answers on the watched socket.
var ErrServerGone = errors.New("the tmux server was replaced")

type Watcher struct {
	// Server is the id of the watched tmux server. tmux reuses session ids,
	// so a watcher that outlived its server must not record the next one.
	Server  string
	Capture func() ([]capture.Session, error)
	Store   Store
	Tracks  func(session string) bool
	Grace   time.Duration
	History int
	Logf    func(format string, args ...any)
	Record  func(s capture.Session, now time.Time)

	sessions map[string]*session
	names    map[string]string
}

type session struct {
	committed *snapshot.Snapshot
	observed  *snapshot.Snapshot
	since     time.Time
}

func (w *Watcher) Run(ctx context.Context, interval time.Duration) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	misses := 0
	for {
		err := w.Tick(time.Now())
		switch {
		case errors.Is(err, ErrServerGone) || errors.Is(err, tmux.ErrServerExiting):
			return nil
		case errors.Is(err, tmux.ErrNoServer):
			if misses++; misses >= 3 {
				return nil
			}
		case err != nil:
			w.Logf("%v", err)
		default:
			misses = 0
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (w *Watcher) Tick(now time.Time) error {
	if w.sessions == nil {
		w.sessions, w.names = map[string]*session{}, map[string]string{}
	}
	// A restore that ends while tmux is being read leaves a half-built capture.
	started := time.Now()
	captured, err := w.Capture()
	if err != nil {
		return err
	}
	for _, c := range captured {
		if w.Server != "" && !strings.HasPrefix(c.Snapshot.Instance, w.Server+"$") {
			return ErrServerGone
		}
	}
	for _, c := range captured {
		name := c.Snapshot.Session
		if old, ok := w.names[c.ID]; ok && old != name {
			w.rename(old, name, c.Snapshot)
		}
		w.names[c.ID] = name
		if !w.Tracks(name) {
			continue
		}
		s := w.session(name)
		if s.committed != nil {
			c.Snapshot = c.Snapshot.KeepLinks(*s.committed)
		}
		if s.observed == nil || !s.observed.Equal(c.Snapshot) {
			s.observed, s.since = &c.Snapshot, now
		}
		if w.Store.RestoringSince(name, started) {
			s.since = now
			continue
		}
		if w.Record != nil {
			w.Record(c, now)
		}
		if !ShouldCommit(s.committed, c.Snapshot, now.Sub(s.since), w.Grace) {
			continue
		}
		if err := w.Store.Save(c.Snapshot, w.History); err != nil {
			w.Logf("save %s: %v", name, err)
			continue
		}
		s.committed = &c.Snapshot
	}
	return nil
}

// ShouldCommit saves gains immediately but holds back losses until they have
// been stable for the grace period, so the teardown that happens when the
// machine shuts down never overwrites a good snapshot. A new session that
// takes a saved session's name never overwrites it while it is smaller.
func ShouldCommit(committed *snapshot.Snapshot, observed snapshot.Snapshot, stable, grace time.Duration) bool {
	switch {
	case committed == nil:
		return true
	case committed.Equal(observed):
		return false
	case committed.Loses(observed):
		return committed.SameOrigin(observed.Origin) && stable >= grace
	}
	return true
}

func (w *Watcher) session(name string) *session {
	if s, ok := w.sessions[name]; ok {
		if s.committed != nil && !w.Store.Saved(name) {
			s.committed = nil
		}
		return s
	}
	s := &session{}
	if snap, err := w.Store.Load(name); err == nil {
		s.committed = &snap
	} else if !errors.Is(err, store.ErrNotFound) {
		w.Logf("load %s: %v", name, err)
	}
	w.sessions[name] = s
	return s
}

func (w *Watcher) rename(from, to string, observed snapshot.Snapshot) {
	if s, ok := w.sessions[from]; ok && s.committed != nil && !s.committed.SameOrigin(observed.Origin) {
		return
	}
	moved, err := w.Store.Rename(from, to)
	if err != nil {
		w.Logf("rename %s to %s: %v", from, to, err)
		return
	}
	s, ok := w.sessions[from]
	delete(w.sessions, from)
	if moved && ok {
		s.committed, s.observed = nil, nil
		w.sessions[to] = s
	}
}
