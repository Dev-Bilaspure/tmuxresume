package scrollback

import (
	"bytes"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/capture"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

type Runner interface {
	Run(args ...string) (string, error)
}

type Store interface {
	SaveScrollback(session, instance, pane string, text []byte) error
}

// Recorder keeps the last Lines lines of output of each shell and command
// pane, so a rebuilt pane can show them again. A pane is read again only
// after it has printed something, and at most once every Gap.
type Recorder struct {
	Lines int
	Gap   time.Duration
	Tmux  Runner
	Store Store
	Logf  func(format string, args ...any)

	last map[string]record
}

type record struct {
	at  time.Time
	sum uint64
}

func (r *Recorder) Record(s capture.Session, now time.Time) {
	if r.Lines <= 0 {
		return
	}
	if r.last == nil {
		r.last = map[string]record{}
	}
	raw := map[string]tmux.Pane{}
	for _, p := range s.Panes {
		raw[p.PaneID] = p
	}
	prefix := s.Snapshot.Instance + " "
	for key := range r.last {
		if id, ok := strings.CutPrefix(key, prefix); ok && raw[id].PaneID == "" {
			delete(r.last, key)
		}
	}
	for _, p := range s.Snapshot.Panes() {
		pane, ok := raw[p.ID]
		if !ok || p.Program.Kind == snapshot.Agent {
			continue
		}
		key := prefix + p.ID
		last, seen := r.last[key]
		if seen && (now.Sub(last.at) < r.Gap || pane.Activity < last.at.Unix()) {
			continue
		}
		text, err := r.read(pane)
		if err != nil {
			r.Logf("read output of %s: %v", p.ID, err)
			continue
		}
		sum := checksum(text)
		r.last[key] = record{now, sum}
		if seen && sum == last.sum {
			continue
		}
		if err := r.Store.SaveScrollback(s.Snapshot.Session, s.Snapshot.Instance, p.ID, text); err != nil {
			r.Logf("save output of %s: %v", p.ID, err)
		}
	}
}

// read returns what the pane shows above the line its cursor is on. A cursor
// partway along a line sits on a prompt, which is left out however many rows
// it wraps over. A full-screen program such as vim is left out too: what is
// kept is the shell it was started from.
func (r *Recorder) read(p tmux.Pane) ([]byte, error) {
	start := "-" + strconv.Itoa(r.Lines)
	if !p.Alternate && p.CursorX == 0 {
		out, err := r.Tmux.Run("capture-pane", "-p", "-e", "-J", "-t", p.PaneID, "-S", start, "-E", strconv.Itoa(p.CursorY-1))
		return trim(out, r.Lines), err
	}
	if !p.Alternate {
		out, err := r.Tmux.Run("capture-pane", "-p", "-e", "-J", "-t", p.PaneID, "-S", start, "-E", strconv.Itoa(p.CursorY))
		return trim(out[:max(strings.LastIndexByte(out, '\n'), 0)], r.Lines), err
	}
	var history string
	if p.History > 0 {
		var err error
		if history, err = r.Tmux.Run("capture-pane", "-p", "-e", "-J", "-t", p.PaneID, "-S", start, "-E", "-1"); err != nil {
			return nil, err
		}
	}
	screen, err := r.Tmux.Run("capture-pane", "-p", "-e", "-J", "-a", "-t", p.PaneID)
	if history != "" {
		screen = history + "\n" + screen
	}
	return trim(screen, r.Lines), err
}

var style = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// trim keeps the last lines of out, without the blank ones at its end, and
// resets the colours afterwards so they don't run into the next prompt.
func trim(out string, lines int) []byte {
	all := strings.Split(out, "\n")
	for i, l := range all {
		all[i] = strings.TrimRight(l, " ")
	}
	for len(all) > 0 && strings.TrimSpace(style.ReplaceAllString(all[len(all)-1], "")) == "" {
		all = all[:len(all)-1]
	}
	if len(all) == 0 {
		return nil
	}
	all = all[max(len(all)-lines, 0):]
	var b bytes.Buffer
	for _, l := range all {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if strings.Contains(out, "\x1b[") {
		b.WriteString("\x1b[0m")
	}
	return b.Bytes()
}

func checksum(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}
