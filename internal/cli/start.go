package cli

import (
	"fmt"
	"strconv"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

const (
	freshServer = time.Minute
	agentPace   = time.Second
)

// restoreOnStart brings saved sessions back when tmux has just started, once
// per server. The empty session tmux was started with makes way for them: it
// is swapped for the saved session of the same name, or, if tmux named it,
// closed in favour of the session saved most recently.
func (a *app) restoreOnStart() {
	a.waitForSession(5 * time.Second)
	started, id, err := a.tmux.Server()
	if err != nil {
		a.warnf("restore on start: %v", err)
		return
	}
	if time.Since(started) > freshServer || !a.store.NewServer(id) {
		return
	}
	snaps, err := a.store.List()
	if err != nil {
		a.warnf("restore on start: %v", err)
		return
	}

	placeholder := a.placeholder()
	var latest *snapshot.Snapshot
	for _, s := range snaps {
		if !a.cfg.Tracks(s.Session) {
			continue
		}
		o := resumeOptions{pace: agentPace, onStart: true}
		switch {
		case s.Session == placeholder:
			err = a.swapIn(s.Session, o)
		case a.tmux.HasSession(s.Session):
			continue
		default:
			err = a.lockedRebuild(s.Session, s.Session, o)
		}
		if err != nil {
			a.warnf("restore %s on start: %v", s.Session, err)
			continue
		}
		fmt.Fprintf(a.out, "restored %s\n", s.Session)
		if latest == nil || s.SavedAt.After(latest.SavedAt) {
			latest = &s
		}
	}
	if _, err := strconv.Atoi(placeholder); err == nil && latest != nil && !a.saved(placeholder) && a.idle(placeholder) {
		a.handOver(placeholder, latest.Session)
	}
}

func (a *app) waitForSession(timeout time.Duration) {
	for deadline := time.Now().Add(timeout); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if sessions, _ := a.tmux.Sessions(); len(sessions) > 0 {
			return
		}
	}
}

// placeholder returns the session tmux was started with, if it is the only
// session and still a single, idle shell.
func (a *app) placeholder() string {
	sessions, err := a.tmux.Sessions()
	if err != nil || len(sessions) != 1 || !a.idle(sessions[0].Name) {
		return ""
	}
	return sessions[0].Name
}

// idle reports whether a session is still a single shell at its prompt, so
// nothing is lost by closing it.
func (a *app) idle(session string) bool {
	captured, err := a.capture()
	if err != nil {
		return false
	}
	for _, c := range captured {
		if s := c.Snapshot; s.Session == session {
			return len(s.Panes()) == 1 && s.Count(snapshot.Shell) == 1
		}
	}
	return false
}

// handOver moves every client on session from to session to, then closes
// from. Clients go first, since tmux detaches them when their session closes.
func (a *app) handOver(from, to string) {
	clients, _ := a.tmux.Clients(from)
	for _, c := range clients {
		if _, err := a.tmux.Run("switch-client", "-c", c, "-t", "="+to); err != nil {
			a.warnf("move %s to %s: %v", c, to, err)
		}
	}
	if _, err := a.tmux.Run("kill-session", "-t", "="+from); err != nil {
		a.warnf("close %s: %v", from, err)
	}
}
