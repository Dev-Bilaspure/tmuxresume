package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

// OpenCode finds the OpenCode TUI. Like Codex, nothing ties a process to its
// session, but OpenCode titles the pane "OC | <session title>", and its
// database lists session titles, which is enough to match them up.
type OpenCode struct {
	// Query runs SQL against OpenCode's database with the given opencode
	// binary and returns the rows as JSON.
	Query func(bin, sql string) ([]byte, error)

	mu       sync.Mutex
	sessions []openCodeSession
	loaded   time.Time
}

type openCodeSession struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Dir     string `json:"directory"`
	Updated int64  `json:"time_updated"`
}

// openCode is shared so that the watcher, which loads agents on every pass,
// keeps the sessions it has already read.
var openCode = &OpenCode{Query: queryOpenCode}

func queryOpenCode(bin, sql string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, "db", "--pure", "--format", "json", sql).Output()
}

// openCodeReload limits how often an unknown title sends tmuxresume back to
// the database.
const openCodeReload = 30 * time.Second

const openCodeFresh = "OpenCode"

var openCodeID = regexp.MustCompile(`^ses_[0-9A-Za-z]{8,64}$`)

func (o *OpenCode) Name() string { return "opencode" }

func (o *OpenCode) Find(pane Pane) (snapshot.AgentSession, string, bool) {
	i := slices.IndexFunc(pane.Procs, func(p Process) bool { return isOpenCode(p.Args) })
	if i < 0 {
		return snapshot.AgentSession{}, "", false
	}
	args := pane.Procs[i].Args
	s := snapshot.AgentSession{Tool: "opencode", Flags: openCodeFlags(args)}
	if pane.Title == openCodeFresh {
		s.New = true
		return s, "", true
	}
	if title, ok := strings.CutPrefix(pane.Title, "OC | "); ok {
		if found, ok := o.match(binary(args[0]), title, pane.Cwd); ok {
			s.ID, s.Name = found.ID, found.Title
			return s, found.Dir, true
		}
	}
	s.ID = openCodeIDFromArgs(args)
	return s, "", true
}

func (o *OpenCode) Resume(s snapshot.AgentSession) ([]string, string) {
	flags := openCodeFlags(append([]string{"opencode"}, s.Flags...))
	switch {
	case s.New:
		return append([]string{"opencode"}, flags...), ""
	case !openCodeID.MatchString(s.ID):
		return append([]string{"opencode"}, flags...), "couldn't tell which OpenCode session was open; find it with /sessions"
	case !o.exists(s.ID):
		note := fmt.Sprintf("OpenCode session %s no longer exists, starting a new one", cmp.Or(s.Name, s.ID))
		return append([]string{"opencode"}, flags...), note
	}
	return append(append([]string{"opencode"}, flags...), "--session", s.ID), ""
}

// match finds the session a pane title names. OpenCode cuts long titles
// short, so the title only has to start the same way. Among several matches,
// sessions in the pane's directory win, then the most recent one.
func (o *OpenCode) match(bin, title, cwd string) (openCodeSession, bool) {
	want := normalize(strings.TrimSuffix(title, "_"))
	if want == "" {
		return openCodeSession{}, false
	}
	find := func() []openCodeSession {
		var found []openCodeSession
		for _, s := range o.sessions {
			if strings.HasPrefix(normalize(s.Title), want) {
				found = append(found, s)
			}
		}
		return found
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	found := find()
	if len(found) == 0 && time.Since(o.loaded) > openCodeReload {
		o.load(bin)
		found = find()
	}
	if len(found) == 0 {
		return openCodeSession{}, false
	}
	return slices.MaxFunc(found, func(a, b openCodeSession) int {
		return cmp.Or(compareBool(a.Dir == cwd, b.Dir == cwd), cmp.Compare(a.Updated, b.Updated))
	}), true
}

func (o *OpenCode) load(bin string) {
	o.loaded = time.Now()
	out, err := o.Query(bin, "select id, title, directory, time_updated from session where parent_id is null")
	if err != nil {
		return
	}
	var sessions []openCodeSession
	if json.Unmarshal(out, &sessions) == nil {
		o.sessions = sessions
	}
}

// exists asks the database, so a session deleted since it was saved opens a
// new one instead of failing. If the database can't be read, it trusts the id.
func (o *OpenCode) exists(id string) bool {
	out, err := o.Query("opencode", "select id from session where id = '"+id+"'")
	if err != nil {
		return true
	}
	var rows []openCodeSession
	return json.Unmarshal(out, &rows) != nil || len(rows) > 0
}

// binary is the opencode the pane ran, so the database is read by the same
// version that wrote it.
func binary(arg0 string) string {
	if filepath.IsAbs(arg0) {
		return arg0
	}
	if path, err := exec.LookPath(arg0); err == nil {
		return path
	}
	return "opencode"
}

var openCodeOneShot = []string{
	"completion", "acp", "mcp", "attach", "run", "debug", "providers", "auth", "agent", "upgrade",
	"uninstall", "serve", "web", "models", "stats", "export", "import", "github", "pr", "session",
	"plugin", "plug", "db",
}

var (
	openCodeValueFlags = []string{"-m", "--model", "--agent"}
	openCodeBoolFlags  = []string{"--auto", "--pure", "--mini"}
	openCodeOtherValue = []string{"-s", "--session", "--prompt", "--port", "--hostname", "--log-level", "--cors", "--mdns-domain", "--replay-limit"}
)

func isOpenCode(args []string) bool {
	if len(args) == 0 {
		return false
	}
	if name := filepath.Base(args[0]); name != "opencode" && name != "opencode.exe" {
		return false
	}
	words := openCodeWords(args[1:])
	return len(words) == 0 || !slices.Contains(openCodeOneShot, words[0])
}

func openCodeWords(args []string) []string {
	var words []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case !strings.HasPrefix(a, "-"):
			words = append(words, a)
		case strings.Contains(a, "="):
		case slices.Contains(openCodeValueFlags, a) || slices.Contains(openCodeOtherValue, a):
			i++
		}
	}
	return words
}

func openCodeIDFromArgs(args []string) string {
	for i := 1; i < len(args); i++ {
		name, value, hasValue := strings.Cut(args[i], "=")
		if name != "-s" && name != "--session" {
			continue
		}
		if !hasValue && i+1 < len(args) {
			value = args[i+1]
		}
		if openCodeID.MatchString(value) {
			return value
		}
	}
	return ""
}

// openCodeFlags keeps the flags worth bringing to the resumed session. It
// also runs on restore, so an edited snapshot can't add others.
func openCodeFlags(args []string) []string {
	var kept []string
	for i := 1; i < len(args); i++ {
		name, _, hasValue := strings.Cut(args[i], "=")
		switch {
		case slices.Contains(openCodeBoolFlags, name):
			kept = append(kept, args[i])
		case slices.Contains(openCodeValueFlags, name) && hasValue:
			kept = append(kept, args[i])
		case slices.Contains(openCodeValueFlags, name) && i+1 < len(args):
			kept = append(kept, args[i], args[i+1])
			i++
		}
	}
	return kept
}
