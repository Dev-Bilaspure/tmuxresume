package agent

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

// Codex finds the OpenAI Codex CLI. Its conversations are held by a daemon
// shared between all running instances, so nothing ties a process to its
// conversation. Codex does title the pane "<thread name> | <dir>", though,
// and lists thread names in session_index.jsonl, which is enough to match
// them up.
type Codex struct {
	Dir string

	once    sync.Once
	threads []codexThread
}

type codexThread struct {
	ID      string    `json:"id"`
	Name    string    `json:"thread_name"`
	Updated time.Time `json:"updated_at"`
}

func CodexHome() string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex")
}

func (c *Codex) Name() string { return "codex" }

func (c *Codex) Runs(args []string) bool {
	i := codexIndex(args)
	if i < 0 {
		return false
	}
	w := words(args[i+1:], slices.Concat(codexValueFlags, codexOtherValue))
	return len(w) == 0 || !slices.Contains(codexOneShot, w[0])
}

func (c *Codex) Find(pane Pane) (snapshot.AgentSession, string, bool) {
	args := pane.Procs[0].Args
	s := snapshot.AgentSession{Tool: "codex", Flags: codexFlags(args)}

	if i := strings.LastIndex(pane.Title, " | "); i >= 0 {
		if t, cwd, ok := c.match(pane.Title[:i], pane.Cwd); ok {
			s.ID, s.Name = t.ID, t.Name
			return s, cwd, true
		}
	} else if pane.Title == filepath.Base(pane.Cwd) {
		s.New = true
		return s, "", true
	}
	s.ID = codexIDFromArgs(args)
	return s, "", true
}

func (c *Codex) Resume(s snapshot.AgentSession) ([]string, string) {
	flags := codexFlags(append([]string{"codex"}, s.Flags...))
	switch {
	case s.New:
		return append([]string{"codex"}, flags...), ""
	case s.ID == "":
		return append([]string{"codex", "resume"}, flags...), ""
	case c.rollout(s.ID) == "":
		note := fmt.Sprintf("Codex thread %s no longer exists, opening the picker instead", cmp.Or(s.Name, s.ID))
		return append([]string{"codex", "resume"}, flags...), note
	}
	return append(append([]string{"codex", "resume"}, flags...), s.ID), ""
}

// match finds the thread a pane's title names. Codex shortens long names in
// the title, so the title only has to start the same way. Among several
// matches, an exact one wins, then threads in the pane's directory, then the
// most recent one.
func (c *Codex) match(title, cwd string) (codexThread, string, bool) {
	want := normalize(title)
	if want == "" {
		return codexThread{}, "", false
	}
	type candidate struct {
		thread codexThread
		cwd    string
		exact  bool
	}
	var found []candidate
	for _, t := range c.index() {
		name := normalize(t.Name)
		if name != "" && (strings.HasPrefix(name, want) || strings.HasPrefix(want, name)) {
			found = append(found, candidate{t, c.cwd(t.ID), name == want})
		}
	}
	if len(found) == 0 {
		return codexThread{}, "", false
	}
	best := slices.MaxFunc(found, func(a, b candidate) int {
		return cmp.Or(compareBool(a.exact, b.exact), compareBool(a.cwd == cwd, b.cwd == cwd), a.thread.Updated.Compare(b.thread.Updated))
	})
	return best.thread, best.cwd, true
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func normalize(name string) string {
	name = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(name), "..."), "…")
	return strings.Join(strings.Fields(name), " ")
}

// index reads session_index.jsonl, where Codex appends an entry each time a
// thread is named or renamed, so the last entry for an id is current.
func (c *Codex) index() []codexThread {
	c.once.Do(func() {
		data, err := os.ReadFile(filepath.Join(c.Dir, "session_index.jsonl"))
		if err != nil {
			return
		}
		latest := map[string]int{}
		for _, line := range bytes.Split(data, []byte("\n")) {
			var t codexThread
			if json.Unmarshal(line, &t) != nil || !validID(t.ID) {
				continue
			}
			if i, ok := latest[t.ID]; ok {
				c.threads[i] = t
				continue
			}
			latest[t.ID] = len(c.threads)
			c.threads = append(c.threads, t)
		}
	})
	return c.threads
}

func (c *Codex) rollout(id string) string {
	if !validID(id) {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(c.Dir, "sessions", "*", "*", "*", "rollout-*-"+id+".jsonl"))
	if len(matches) == 0 {
		return ""
	}
	return matches[0]
}

var codexCwds sync.Map

// cwd reads a thread's directory from the first line of its rollout file. It
// never changes, so it is remembered for the life of the process.
func (c *Codex) cwd(id string) string {
	key := c.Dir + "\x00" + id
	if v, ok := codexCwds.Load(key); ok {
		return v.(string)
	}
	path := c.rollout(id)
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	line, _ := bufio.NewReaderSize(f, 64<<10).ReadBytes('\n')
	var meta struct {
		Payload struct {
			Cwd string `json:"cwd"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &meta) != nil {
		return ""
	}
	codexCwds.Store(key, meta.Payload.Cwd)
	return meta.Payload.Cwd
}

var codexOneShot = []string{
	"exec", "e", "review", "login", "logout", "mcp", "plugin", "app-server", "remote-control",
	"completion", "update", "doctor", "sandbox", "debug", "queue", "archive", "delete",
	"migrate-rollouts", "migrate-nfs-db", "unarchive", "exec-server", "features", "help", "mcp-server",
}

var (
	codexValueFlags = []string{"-m", "--model", "-p", "--profile", "-s", "--sandbox", "-a", "--ask-for-approval", "--add-dir", "--enable", "--disable", "--local-provider"}
	codexBoolFlags  = []string{"--oss", "--search", "--dangerously-bypass-approvals-and-sandbox", "--no-alt-screen"}
	codexOtherValue = []string{"-c", "--config", "-i", "--image", "-C", "--cd", "--remote", "--remote-auth-token-env", "--env"}
)

func codexIndex(args []string) int {
	switch {
	case len(args) > 0 && filepath.Base(args[0]) == "codex":
		return 0
	case len(args) > 1 && strings.HasSuffix(args[1], "codex.js"):
		return 1
	}
	return -1
}

func codexIDFromArgs(args []string) string {
	i := codexIndex(args)
	if i < 0 {
		return ""
	}
	w := words(args[i+1:], slices.Concat(codexValueFlags, codexOtherValue))
	if len(w) >= 2 && w[0] == "resume" && validID(w[1]) {
		return w[1]
	}
	return ""
}

func codexFlags(args []string) []string {
	i := codexIndex(args)
	if i < 0 {
		return nil
	}
	return keepFlags(args[i+1:], codexBoolFlags, codexValueFlags)
}
