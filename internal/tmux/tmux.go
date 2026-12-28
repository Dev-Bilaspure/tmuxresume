package tmux

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrNoServer = errors.New("no tmux server running")

// ErrServerExiting means the server is shutting down. tmux 3.0 and 3.1 wait
// for run-shell jobs, such as the watcher, before they finish exiting.
var ErrServerExiting = fmt.Errorf("%w: it is shutting down", ErrNoServer)

const Sep = "\t"

type Client struct {
	Bin    string
	Socket string
	Name   string
	// Timeout bounds each command, so a hung server can't hang tmuxresume.
	// Zero means 10 seconds.
	Timeout time.Duration
}

func FromEnv(name, socket string) Client {
	if name == "" && socket == "" {
		if env := os.Getenv("TMUX"); env != "" {
			socket, _, _ = strings.Cut(env, ",")
		}
	}
	return Client{Name: name, Socket: socket}
}

func (c Client) Label() string {
	switch {
	case c.Socket != "":
		return filepath.Base(c.Socket)
	case c.Name != "":
		return c.Name
	}
	return "default"
}

// Key names the server's socket uniquely, for a directory of its own. A
// socket in tmux's own directory goes by its name, which is what -L takes,
// and one elsewhere by its name and a hash of its path, since two of those
// can share a name.
func (c Client) Key() string {
	if c.Socket == "" || sameFile(filepath.Dir(c.Socket), socketDir()) {
		return c.Label()
	}
	path, err := filepath.Abs(c.Socket)
	if err != nil {
		path = c.Socket
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(dir, filepath.Base(path))
	}
	sum := sha256.Sum256([]byte(path))
	return fmt.Sprintf("%s-%x", filepath.Base(path), sum[:4])
}

// socketDir is where tmux keeps the sockets -L names.
func socketDir() string {
	return filepath.Join(cmp.Or(os.Getenv("TMUX_TMPDIR"), "/tmp"), "tmux-"+strconv.Itoa(os.Getuid()))
}

func sameFile(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

func (c Client) Path() string {
	if c.Bin != "" {
		return c.Bin
	}
	return "tmux"
}

func (c Client) Args(args ...string) []string {
	var global []string
	switch {
	case c.Socket != "":
		global = []string{"-S", c.Socket}
	case c.Name != "":
		global = []string{"-L", c.Name}
	}
	return append(global, args...)
}

func (c Client) Run(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cmp.Or(c.Timeout, 10*time.Second))
	defer cancel()
	return c.run(ctx, args...)
}

// Wait runs a command that waits on the user, such as display-popup, with no
// time limit.
func (c Client) Wait(args ...string) (string, error) {
	return c.run(context.Background(), args...)
}

func (c Client) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, c.Path(), append([]string{"-u"}, c.Args(args...)...)...)
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("tmux %s: no answer from the tmux server", args[0])
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		switch {
		case strings.HasPrefix(msg, "no server running") || strings.Contains(msg, "error connecting to"):
			return "", ErrNoServer
		case strings.Contains(msg, "server exited unexpectedly"):
			return "", ErrServerExiting
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("tmux %s: %s", args[0], msg)
	}
	text := strings.TrimRight(string(out), "\n")
	if formats(args[0]) && c.escapesDollars() {
		text = unescapeDollars(text)
	}
	return text, nil
}

// formats reports whether a command prints formats or option values, which
// tmux 3.4 escapes, rather than pane contents, which it doesn't.
func formats(command string) bool {
	switch command {
	case "display-message", "list-panes", "list-windows", "list-sessions", "list-clients", "show-options":
		return true
	}
	return false
}

var dollarEscapes sync.Map

// escapesDollars reports whether this tmux puts a backslash before every $ in
// formats and option values, as tmux 3.4 does.
func (c Client) escapesDollars() bool {
	if known, ok := dollarEscapes.Load(c.Path()); ok {
		return known.(bool)
	}
	version, _ := c.Version()
	escapes := escapesDollars(version)
	dollarEscapes.Store(c.Path(), escapes)
	return escapes
}

func escapesDollars(version string) bool {
	return strings.HasPrefix(version, "tmux 3.4")
}

func unescapeDollars(s string) string {
	return strings.ReplaceAll(s, `\$`, "$")
}

func (c Client) Version() (string, error) {
	out, err := exec.Command(c.Path(), "-V").Output()
	return strings.TrimSpace(string(out)), err
}

// OriginOption is set on sessions tmuxresume rebuilds, to the origin of the
// session they were saved from.
const OriginOption = "@tmuxresume-origin"

// GroupOption is set on sessions tmuxresume rebuilds as part of a session
// group, to the id of the group they were saved in.
const GroupOption = "@tmuxresume-group"

// LinkOption is set on windows tmuxresume rebuilds that were linked into more
// than one session, to the link they were saved with.
const LinkOption = "@tmuxresume-link"

// WatcherOption holds the version of tmuxresume recording the server.
const WatcherOption = "@tmuxresume-watcher"

// ShownOption is set on a restored pane once its saved output is shown.
const ShownOption = "@tmuxresume-shown"

// ReadyOption is set on a restored pane once its window has its final layout,
// so the pane can wait for its final size before drawing anything.
const ReadyOption = "@tmuxresume-ready"

// A session's origin identifies it across tmux restarts: when, and as which
// id, the session it was first saved from was created.
var originFormat = "#{" + OriginOption + "}" + Sep + "#{session_created}#{session_id}"

func (r *fields) origin() string {
	saved, created := r.str(), r.str()
	return cmp.Or(saved, created)
}

var groupFormat = "#{" + GroupOption + "}" + Sep + "#{?session_grouped,#{session_group},}"

type Session struct {
	Name    string
	Origin  string
	Windows int
}

func (c Client) Sessions() ([]Session, error) {
	out, err := c.Run("list-sessions", "-F", strings.Join([]string{"#{session_name}", originFormat, "#{session_windows}"}, Sep))
	if err != nil || out == "" {
		return nil, err
	}
	var sessions []Session
	for _, line := range strings.Split(out, "\n") {
		r := fields{f: strings.Split(line, Sep)}
		if len(r.f) != 4 {
			return nil, fmt.Errorf("unexpected list-sessions line: %q", line)
		}
		s := Session{Name: r.str(), Origin: r.origin(), Windows: r.int()}
		if r.err != nil {
			return nil, fmt.Errorf("parse list-sessions line %q: %w", line, r.err)
		}
		sessions = append(sessions, s)
	}
	return sessions, nil
}

// Server returns when the tmux server started, and an id for this run of it.
func (c Client) Server() (time.Time, string, error) {
	out, err := c.Run("display-message", "-p", "#{start_time}"+Sep+"#{pid}")
	if err != nil {
		return time.Time{}, "", err
	}
	start, pid, _ := strings.Cut(out, Sep)
	secs, err := strconv.ParseInt(start, 10, 64)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("unexpected tmux output %q", out)
	}
	return time.Unix(secs, 0), start + "-" + pid, nil
}

func (c Client) Clients(session string) ([]string, error) {
	out, err := c.Run("list-clients", "-t", "="+session, "-F", "#{client_name}")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

func (c Client) HasSession(name string) bool {
	_, err := c.Run("has-session", "-t", "="+name)
	return err == nil
}

type Pane struct {
	Server      string
	SessionID   string
	SessionName string
	Origin      string
	// Group identifies the session group the pane's session is in, or is
	// empty if it isn't in one. See ParsePanes.
	Group    string
	WindowID string
	// Link identifies the window across the sessions it is linked into and
	// across restores. Linked reports whether it is in more than one
	// session, counting a session group as one, or was rebuilt as a linked
	// window, whose other sessions may not be back yet. See ParsePanes.
	Link         string
	Linked       bool
	WindowIndex  int
	WindowName   string
	AutoRename   bool
	Layout       string
	WindowActive bool
	Zoomed       bool
	Activity     int64
	PaneID       string
	PaneIndex    int
	PaneActive   bool
	PID          int
	Path         string
	Command      string
	Title        string
	CursorX      int
	CursorY      int
	History      int
	Alternate    bool

	tmuxGroup string
}

var paneFormat = strings.Join([]string{
	"#{start_time}-#{pid}", "#{session_id}", "#{session_name}", originFormat, groupFormat, "#{window_id}", "#{" + LinkOption + "}", "#{window_index}", "#{window_name}", "#{automatic-rename}",
	"#{window_layout}", "#{window_active}", "#{window_zoomed_flag}", "#{window_activity}", "#{pane_id}", "#{pane_index}",
	"#{pane_active}", "#{pane_pid}", "#{pane_current_path}", "#{pane_current_command}", "#{pane_title}",
	"#{cursor_x}", "#{cursor_y}", "#{history_size}", "#{alternate_on}",
}, Sep)

func (c Client) Panes() ([]Pane, error) {
	out, err := c.Run("list-panes", "-a", "-F", paneFormat)
	if err != nil {
		return nil, err
	}
	return ParsePanes(out)
}

// ParsePanes skips a line it can't read, such as one for a pane whose
// directory has a tab or newline in its name, rather than lose every pane.
//
// A session group's id is the one tmuxresume rebuilt it under, if any of its
// sessions has one. Otherwise it is tmux's name for the group, which lasts as
// long as the group does, within this run of the server. A window's link works
// the same way: the one tmuxresume rebuilt it under, or its id in this run.
func ParsePanes(out string) ([]Pane, error) {
	var panes []Pane
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		r := fields{f: strings.Split(line, Sep)}
		if len(r.f) != strings.Count(paneFormat, Sep)+1 {
			continue
		}
		p := Pane{
			Server:       r.str(),
			SessionID:    r.str(),
			SessionName:  r.str(),
			Origin:       r.origin(),
			Group:        r.str(),
			tmuxGroup:    r.str(),
			WindowID:     r.str(),
			Link:         r.str(),
			WindowIndex:  r.int(),
			WindowName:   r.str(),
			AutoRename:   r.bool(),
			Layout:       r.str(),
			WindowActive: r.bool(),
			Zoomed:       r.bool(),
			Activity:     int64(r.int()),
			PaneID:       r.str(),
			PaneIndex:    r.int(),
			PaneActive:   r.bool(),
			PID:          r.int(),
			Path:         r.str(),
			Command:      r.str(),
			Title:        r.str(),
			CursorX:      r.int(),
			CursorY:      r.int(),
			History:      r.int(),
			Alternate:    r.bool(),
		}
		if r.err != nil {
			continue
		}
		panes = append(panes, p)
	}
	resolveGroups(panes)
	resolveLinks(panes)
	return panes, nil
}

func resolveGroups(panes []Pane) {
	saved := map[string]string{}
	for _, p := range panes {
		if p.tmuxGroup != "" && p.Group != "" && (saved[p.tmuxGroup] == "" || p.Group < saved[p.tmuxGroup]) {
			saved[p.tmuxGroup] = p.Group
		}
	}
	for i, p := range panes {
		if p.tmuxGroup != "" {
			panes[i].Group = cmp.Or(saved[p.tmuxGroup], p.Server+"/"+p.tmuxGroup)
		}
	}
}

// resolveLinks counts the places each window is in. Sessions in a group show
// their shared windows at the same indexes, so the group counts once.
func resolveLinks(panes []Pane) {
	places := map[string]map[string]bool{}
	for i, p := range panes {
		panes[i].Linked = p.Link != ""
		panes[i].Link = cmp.Or(p.Link, p.Server+"/"+p.WindowID)
		if places[p.WindowID] == nil {
			places[p.WindowID] = map[string]bool{}
		}
		places[p.WindowID][cmp.Or(p.Group, p.SessionID)+":"+strconv.Itoa(p.WindowIndex)] = true
	}
	for i, p := range panes {
		panes[i].Linked = p.Linked || len(places[p.WindowID]) > 1
	}
}

type fields struct {
	f   []string
	i   int
	err error
}

func (r *fields) str() string {
	s := r.f[r.i]
	r.i++
	return s
}

func (r *fields) int() int {
	n, err := strconv.Atoi(r.str())
	if err != nil && r.err == nil {
		r.err = err
	}
	return n
}

func (r *fields) bool() bool {
	s := r.str()
	return s == "1" || s == "on"
}
