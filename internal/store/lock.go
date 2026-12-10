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
}

// Lock takes the watcher lock, so only one watcher records each tmux server.
func (s Store) Lock() (*Lock, error) {
	l, err := lock(filepath.Join(s.Dir, "watch.lock"))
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
	deadline := time.Now().Add(timeout)
	for {
		l, err := lock(s.restoreLock(name))
		if !errors.Is(err, ErrLocked) || time.Now().After(deadline) {
			return l, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (s Store) Restoring(name string) bool {
	return held(s.restoreLock(name))
}

func (s Store) restoreLock(name string) string {
	return filepath.Join(s.Dir, "restoring", url.PathEscape(name)+".lock")
}

func (l *Lock) Release() {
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
