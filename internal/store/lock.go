package store

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

var ErrLocked = errors.New("lock is held by another process")

type Lock struct {
	f *os.File
	// stamp is set on restore locks, whose release is recorded as the
	// file's modification time.
	stamp bool
}

// Lock takes the watcher lock, so only one watcher records each tmux socket.
// It waits up to timeout for a watcher that is on its way out.
func (s Store) Lock(timeout time.Duration) (*Lock, error) {
	l, err := wait(filepath.Join(s.Dir, "watch.lock"), timeout)
	if err != nil {
		return nil, err
	}
	_ = l.f.Truncate(0)
	_, _ = l.f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return l, nil
}

func (s Store) WatcherRunning() bool {
	return held(filepath.Join(s.Dir, "watch.lock"))
}

// LockRestore marks a session as being restored until the lock is released.
// If another restore of the same session is under way it waits for it, up to
// timeout.
func (s Store) LockRestore(name string, timeout time.Duration) (*Lock, error) {
	l, err := wait(s.restoreLock(name), timeout)
	if l != nil {
		l.stamp = true
	}
	return l, err
}

// LockGroup makes restores of sessions from one session group take turns, so
// only the first builds the group's windows and the rest join it.
func (s Store) LockGroup(id string, timeout time.Duration) (*Lock, error) {
	return wait(filepath.Join(s.Dir, "restoring", "groups", url.PathEscape(id)+".lock"), timeout)
}

// LockLinks makes restores of sessions with linked windows take turns, so
// each window is built by one of them and linked by the rest.
func (s Store) LockLinks(timeout time.Duration) (*Lock, error) {
	return wait(filepath.Join(s.Dir, "links.lock"), timeout)
}

func wait(path string, timeout time.Duration) (*Lock, error) {
	deadline := time.Now().Add(timeout)
	for {
		l, err := lock(path)
		if !errors.Is(err, ErrLocked) || time.Now().After(deadline) {
			return l, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (s Store) Restoring(name string) bool {
	return held(s.restoreLock(name))
}

// RestoringSince reports whether a session is being restored, or was at any
// time since t. Some file systems keep modification times to the second, so a
// restore that ended up to a second before t counts too.
func (s Store) RestoringSince(name string, t time.Time) bool {
	if s.Restoring(name) {
		return true
	}
	info, err := os.Stat(s.restoreLock(name))
	return err == nil && info.ModTime().After(t.Add(-time.Second))
}

func (s Store) restoreLock(name string) string {
	return filepath.Join(s.Dir, "restoring", url.PathEscape(name)+".lock")
}

func (l *Lock) Release() {
	if l.stamp {
		now := time.Now()
		_ = os.Chtimes(l.f.Name(), now, now)
	}
	_ = unix.Flock(int(l.f.Fd()), unix.LOCK_UN)
	l.f.Close()
}

func lock(path string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return &Lock{f: f}, nil
}

func held(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
		return errors.Is(err, unix.EWOULDBLOCK)
	}
	_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
	return false
}
