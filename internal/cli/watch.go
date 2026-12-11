package cli

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Dev-Bilaspure/tmuxresume/internal/config"
	"github.com/Dev-Bilaspure/tmuxresume/internal/scrollback"
	"github.com/Dev-Bilaspure/tmuxresume/internal/store"
	"github.com/Dev-Bilaspure/tmuxresume/internal/watch"
)

const (
	maxLogSize = 1 << 20
	// handover is how long a new watcher waits for the one recording the
	// previous tmux server on the same socket to notice and stop.
	handover = 10 * time.Second
)

func watchCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:    "watch",
		Short:  "Record sessions until the tmux server exits (started by tmux)",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE:   func(*cobra.Command, []string) error { return a.watch() },
	}
}

func (a *app) watch() error {
	_, server, err := a.tmux.Server()
	if err != nil {
		return err
	}
	lock, err := a.store.Lock(handover)
	if errors.Is(err, store.ErrLocked) {
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Release()

	logger, closeLog, err := openLog(filepath.Join(a.store.Dir, "watch.log"))
	if err != nil {
		return err
	}
	defer closeLog()
	a.out, a.errOut = logWriter{logger}, logWriter{logger}
	a.bindPicker(a.cfg.Picker.Key)
	if a.cfg.Restore.OnStart {
		a.restoreOnStart()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	recorder := &scrollback.Recorder{Lines: a.cfg.Restore.Scrollback, Gap: scrollbackGap, Tmux: a.tmux, Store: a.store, Logf: logger.Printf}
	if recorder.Lines == 0 {
		a.dropScrollback()
	}
	var w *watch.Watcher
	live := &liveConfig{path: a.cfgPath, cfg: a.cfg, changed: func(old, cur config.Config) {
		w.Grace, w.History = cur.Watch.Grace, cur.Watch.History
		if old.Picker.Key != cur.Picker.Key {
			a.unbindPicker(old.Picker.Key)
			a.bindPicker(cur.Picker.Key)
		}
		if recorder.Lines = cur.Restore.Scrollback; recorder.Lines == 0 && old.Restore.Scrollback != 0 {
			a.dropScrollback()
		}
	}}
	w = &watch.Watcher{
		Server:  server,
		Capture: a.capture,
		Store:   a.store,
		Tracks:  live.Tracks,
		Grace:   a.cfg.Watch.Grace,
		History: a.cfg.Watch.History,
		Logf:    logger.Printf,
		Record:  recorder.Record,
	}
	logger.Printf("watching tmux socket %s", a.tmux.Label())
	return w.Run(ctx, a.cfg.Watch.Interval)
}

func openLog(path string) (*log.Logger, func(), error) {
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogSize {
		_ = os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("open log: %w", err)
	}
	return log.New(f, "", log.LstdFlags), func() { f.Close() }, nil
}

type logWriter struct{ *log.Logger }

func (w logWriter) Write(p []byte) (int, error) {
	w.Print(string(p))
	return len(p), nil
}

type liveConfig struct {
	path    string
	modTime time.Time
	cfg     config.Config
	changed func(old, cur config.Config)
}

func (l *liveConfig) Tracks(session string) bool {
	l.reload()
	return l.cfg.Tracks(session)
}

func (l *liveConfig) reload() {
	old := l.cfg
	info, err := os.Stat(l.path)
	switch {
	case err != nil && !l.modTime.IsZero():
		l.cfg, l.modTime = config.Default(), time.Time{}
	case err == nil && !info.ModTime().Equal(l.modTime):
		if cfg, err := config.Load(l.path); err == nil {
			l.cfg = cfg
		}
		l.modTime = info.ModTime()
	default:
		return
	}
	if l.changed != nil {
		l.changed(old, l.cfg)
	}
}
