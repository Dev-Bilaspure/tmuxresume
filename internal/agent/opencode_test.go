package agent

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
)

const (
	alphaID = "ses_d9b5591f8ffedsTS5Zr8EVY8Xh"
	longID  = "ses_d9b54a18affe7oFxuJz21MdGd2"
	otherID = "ses_d9b54a18affe7oFxuJz21MdGd3"
)

func fakeOpenCode(queries *int) *OpenCode {
	return &OpenCode{Query: func(_, sql string) ([]byte, error) {
		*queries++
		if strings.Contains(sql, "where id =") {
			if strings.Contains(sql, alphaID) {
				return []byte(`[{"id":"` + alphaID + `"}]`), nil
			}
			return []byte(`[]`), nil
		}
		return []byte(`[
			{"id":"` + alphaID + `","title":"Fix the login bug","directory":"/work/api","time_updated":100},
			{"id":"` + longID + `","title":"Refactor the authentication middleware and sessions","directory":"/work/api","time_updated":200},
			{"id":"` + otherID + `","title":"Refactor the authentication middleware for web","directory":"/work/web","time_updated":300}
		]`), nil
	}}
}

func TestOpenCodeRuns(t *testing.T) {
	yes := [][]string{
		{"opencode"},
		{"/usr/local/lib/node_modules/opencode-ai/bin/opencode.exe", "-m", "anthropic/sonnet"},
		{"opencode", "--session", alphaID},
		{"opencode", "."},
	}
	no := [][]string{
		{"opencode", "run", "fix it"},
		{"opencode", "serve", "--port", "4096"},
		{"opencode", "--log-level", "DEBUG", "db", "select 1"},
		{"opencode-helper"},
		nil,
	}
	for _, args := range yes {
		if !(&OpenCode{}).Runs(args) {
			t.Errorf("Runs(%q) = false", args)
		}
	}
	for _, args := range no {
		if (&OpenCode{}).Runs(args) {
			t.Errorf("Runs(%q) = true", args)
		}
	}
}

func TestOpenCodeFind(t *testing.T) {
	queries := 0
	o := fakeOpenCode(&queries)
	pane := func(title, cwd string, args ...string) Pane {
		return Pane{Procs: []Process{{PID: 2, Args: append([]string{"opencode"}, args...)}}, Title: title, Cwd: cwd}
	}
	tests := []struct {
		name string
		pane Pane
		want snapshot.AgentSession
		dir  string
	}{
		{
			"by title", pane("OC | Fix the login bug", "/work/api", "-m", "fake/model"),
			snapshot.AgentSession{Tool: "opencode", ID: alphaID, Name: "Fix the login bug", Flags: []string{"-m", "fake/model"}},
			"/work/api",
		},
		{
			"shortened title, pane's directory wins", pane("OC | Refactor the authentication middl…", "/work/api"),
			snapshot.AgentSession{Tool: "opencode", ID: longID, Name: "Refactor the authentication middleware and sessions"},
			"/work/api",
		},
		{
			"shortened title, most recent elsewhere", pane("OC | Refactor the authentication middl_", "/tmp"),
			snapshot.AgentSession{Tool: "opencode", ID: otherID, Name: "Refactor the authentication middleware for web"},
			"/work/web",
		},
		{
			"no conversation yet", pane("OpenCode", "/work/api", "--agent", "plan"),
			snapshot.AgentSession{Tool: "opencode", New: true, Flags: []string{"--agent", "plan"}},
			"",
		},
		{
			"unknown title falls back to argv", pane("OC | Something else", "/work/api", "-s", alphaID),
			snapshot.AgentSession{Tool: "opencode", ID: alphaID},
			"",
		},
		{
			"titles turned off", pane("box.local", "/work/api"),
			snapshot.AgentSession{Tool: "opencode"},
			"",
		},
	}
	for _, tt := range tests {
		s, dir, ok := o.Find(tt.pane)
		if !ok || dir != tt.dir || s.ID != tt.want.ID || s.Name != tt.want.Name || s.New != tt.want.New || !slices.Equal(s.Flags, tt.want.Flags) {
			t.Errorf("%s: got %+v %q %v", tt.name, s, dir, ok)
		}
	}
	if queries != 1 {
		t.Errorf("read the database %d times, want once", queries)
	}
}

func TestOpenCodeFindsNewSessionsWithAKnownTitle(t *testing.T) {
	queries := 0
	o := fakeOpenCode(&queries)
	pane := Pane{Procs: []Process{{Args: []string{"opencode"}}}, Title: "OC | Fix the login bug", Cwd: "/work/api"}
	if s, _, _ := o.Find(pane); s.ID != alphaID {
		t.Fatalf("got %+v", s)
	}
	newer := "ses_d9b5591f8ffedsTS5Zr8EVY8Xi"
	query := o.Query
	o.Query = func(bin, sql string) ([]byte, error) {
		out, err := query(bin, sql)
		return []byte(strings.Replace(string(out), "]", `,{"id":"`+newer+`","title":"Fix the login bug","directory":"/work/api","time_updated":900}]`, 1)), err
	}
	o.loaded = o.loaded.Add(-time.Minute)
	if s, _, _ := o.Find(pane); s.ID != newer {
		t.Errorf("a new session with a title already seen was missed: %+v", s)
	}
}

func TestOpenCodeResume(t *testing.T) {
	queries := 0
	o := fakeOpenCode(&queries)
	tests := []struct {
		s    snapshot.AgentSession
		want []string
		note string
	}{
		{snapshot.AgentSession{ID: alphaID, Flags: []string{"-m", "fake/model", "--port", "1"}}, []string{"opencode", "-m", "fake/model", "--session", alphaID}, ""},
		{snapshot.AgentSession{New: true, Flags: []string{"--auto"}}, []string{"opencode", "--auto"}, ""},
		{snapshot.AgentSession{ID: longID, Name: "Refactor"}, []string{"opencode"}, "no longer exists"},
		{snapshot.AgentSession{ID: "ses_x'; drop table session; --"}, []string{"opencode"}, "/sessions"},
		{snapshot.AgentSession{}, []string{"opencode"}, "/sessions"},
	}
	for _, tt := range tests {
		args, note := o.Resume(tt.s)
		if !slices.Equal(args, tt.want) || tt.note == "" && note != "" || !strings.Contains(note, tt.note) {
			t.Errorf("Resume(%+v) = %q, %q", tt.s, args, note)
		}
	}

	broken := &OpenCode{Query: func(string, string) ([]byte, error) { return nil, errors.New("no opencode") }}
	if args, _ := broken.Resume(snapshot.AgentSession{ID: alphaID}); !slices.Equal(args, []string{"opencode", "--session", alphaID}) {
		t.Errorf("without a readable database: %q", args)
	}
}
