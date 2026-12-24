package restore

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dev-Bilaspure/tmuxresume/internal/agent"
	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
	"github.com/Dev-Bilaspure/tmuxresume/internal/snapshot"
	"github.com/Dev-Bilaspure/tmuxresume/internal/tmux"
)

const id = "cf935f03-d89f-4570-a838-07eb766d3df5"

type fakeRunner struct {
	calls   []string
	base    string
	panes   int
	failOn  string
	replies map[string][]string
}

func (f *fakeRunner) Run(args ...string) (string, error) {
	call := shell.Join(args)
	f.calls = append(f.calls, call)
	if f.failOn != "" && strings.HasPrefix(call, f.failOn) {
		return "", errors.New("boom")
	}
	if replies := f.replies[args[0]]; len(replies) > 0 {
		f.replies[args[0]] = replies[1:]
		return replies[0], nil
	}
	pane := fmt.Sprintf("%%%d", f.panes)
	switch args[0] {
	case "new-session":
		f.panes++
		return f.base + tmux.Sep + pane, nil
	case "new-window":
		f.panes++
		t := args[slices.Index(args, "-t")+1]
		return t[strings.LastIndexByte(t, ':')+1:] + tmux.Sep + pane, nil
	case "split-window":
		f.panes++
		return pane, nil
	}
	return "", nil
}

func (f *fakeRunner) has(t *testing.T, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(f.calls, w) {
			t.Errorf("missing call %q in:\n%s", w, strings.Join(f.calls, "\n"))
		}
	}
}

func schema() snapshot.Snapshot {
	return snapshot.Snapshot{
		Session: "schema",
		Origin:  "1765000000",
		Windows: []snapshot.Window{
			{Index: 1, Name: "auth", Layout: "b25d,200x50,0,0{100x50,0,0,0,99x50,101,0,1}", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/work/auth", Program: snapshot.Program{Kind: snapshot.Agent, Agent: &snapshot.AgentSession{Tool: "claude", ID: id, Name: "auth-service", Flags: []string{"--model", "opus"}}}},
				{Index: 1, Cwd: "/work/auth", Active: true, Program: snapshot.Program{Kind: snapshot.Shell}},
			}},
			{Index: 2, Name: "zsh", AutoRename: true, Active: true, Layout: "abcd,200x50,0,0,2", Panes: []snapshot.Pane{
				{Index: 0, Cwd: "/work/api", Program: snapshot.Program{Kind: snapshot.Command, Command: []string{"npm", "run", "dev"}}},
			}},
		},
	}
}

func exists(string) bool { return true }

func claude(t *testing.T, withTranscript bool) []agent.Agent {
	return []agent.Agent{agent.LoadClaude(claudeDir(t, withTranscript))}
}

func claudeDir(t *testing.T, withTranscript bool) string {
	t.Helper()
	dir := t.TempDir()
	if withTranscript {
		write(t, filepath.Join(dir, "projects", "-work-auth", id+".jsonl"), "")
	}
	return dir
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRestore(t *testing.T) {
	r := &fakeRunner{base: "0"}
	if err := Restore(r, schema(), Options{Agents: claude(t, true), DirExists: exists}); err != nil {
		t.Fatal(err)
	}
	r.has(t,
		"new-session -d -s schema -x 200 -y 50 -n auth -c /work/auth -P -F '#{window_index}"+tmux.Sep+"#{pane_id}'",
		"move-window -s '=schema:0' -t '=schema:1'",
		"set-option -t '=schema:' @tmuxresume-origin 1765000000",
		"split-window -d -t %0 -c /work/auth -P -F '#{pane_id}'",
		"select-layout -t %0 'b25d,200x50,0,0{100x50,0,0,0,99x50,101,0,1}'",
		"send-keys -t %0 -l -- 'claude --resume "+id+" --model opus'",
		"send-keys -t %0 Enter",
		"select-pane -t %1",
		"new-window -d -t '=schema:2' -c /work/api -P -F '#{window_index}"+tmux.Sep+"#{pane_id}'",
		"send-keys -t %2 -l -- 'npm run dev'",
		"select-window -t '=schema:2'",
	)
	if slices.Contains(r.calls, "send-keys -t %2 Enter") {
		t.Error("arbitrary command was executed instead of staged")
	}
}

func TestRestoreRestartsSafePrograms(t *testing.T) {
	command := func(args ...string) []snapshot.Pane {
		return []snapshot.Pane{{Cwd: "/work", Program: snapshot.Program{Kind: snapshot.Command, Command: args}}}
	}
	snap := snapshot.Snapshot{Session: "edit", Windows: []snapshot.Window{
		{Index: 0, Name: "code", Panes: command("nvim", "main.go")},
		{Index: 1, Name: "batch", Panes: command("vim", "-c", "wq", "main.go")},
	}}
	r := &fakeRunner{base: "0"}
	if err := Restore(r, snap, Options{DirExists: exists}); err != nil {
		t.Fatal(err)
	}
	r.has(t, "send-keys -t %0 -l -- 'nvim main.go'", "send-keys -t %0 Enter", "send-keys -t %1 -l -- 'vim -c wq main.go'")
	if slices.Contains(r.calls, "send-keys -t %1 Enter") {
		t.Error("ran a vim that runs commands on start")
	}
}

func TestRestoreOptions(t *testing.T) {
	r := &fakeRunner{base: "1"}
	var warnings []string
	err := Restore(r, schema(), Options{
		Name:      "copy",
		Home:      "/home/me",
		DirExists: func(p string) bool { return p != "/work/api" },
		Agents:    claude(t, false),
		Runs:      func(c string) bool { return c == "npm run dev" },
		Warnf:     func(f string, a ...any) { warnings = append(warnings, fmt.Sprintf(f, a...)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	r.has(t,
		"send-keys -t %0 -l -- 'claude --resume --model opus'",
		"new-window -d -t '=copy:2' -c /home/me -P -F '#{window_index}"+tmux.Sep+"#{pane_id}'",
		"send-keys -t %2 Enter",
	)
	for _, c := range r.calls {
		if strings.HasPrefix(c, "move-window") {
			t.Error("moved a window already at the right index")
		}
	}
	if len(warnings) != 2 {
		t.Errorf("warnings = %q", warnings)
	}
}

func TestRestoreCleansUpOnFailure(t *testing.T) {
	r := &fakeRunner{base: "1", failOn: "new-window"}
	if err := Restore(r, schema(), Options{Agents: claude(t, true), DirExists: exists}); err == nil {
		t.Fatal("expected error")
	}
	if last := r.calls[len(r.calls)-1]; last != "kill-session -t '=schema'" {
		t.Errorf("last call = %q", last)
	}
}

func TestRestoreMarksTheGroup(t *testing.T) {
	snap := schema()
	snap.Group = "1765000000-7/schema"
	r := &fakeRunner{base: "1"}
	if err := Restore(r, snap, Options{Agents: claude(t, true), DirExists: exists}); err != nil {
		t.Fatal(err)
	}
	r.has(t, "set-option -t '=schema:' @tmuxresume-group 1765000000-7/schema")
}

func TestRestoreMarksLinkedWindows(t *testing.T) {
	snap := schema()
	snap.Windows[0].Link, snap.Windows[1].Link = "1765000000-7/@1", "1765000000-7/@1"
	snap.Windows[1].Index = 4
	links := map[string]string{"other": "@9"}
	r := &fakeRunner{base: "1"}
	if err := Restore(r, snap, Options{Agents: claude(t, true), DirExists: exists, Links: links}); err != nil {
		t.Fatal(err)
	}
	r.has(t,
		"set-option -w -t %1 @tmuxresume-link 1765000000-7/@1",
		"link-window -d -s '=schema:1' -t '=schema:4'",
	)
	if want := map[string]string{"other": "@9", "1765000000-7/@1": "=schema:1"}; !maps.Equal(links, want) {
		t.Errorf("links = %v, want %v", links, want)
	}
}

func TestRestoreLinksRunningWindows(t *testing.T) {
	snap := schema()
	snap.Windows[1].Link = "1765000000-7/@2"
	r := &fakeRunner{base: "1"}
	opts := Options{Agents: claude(t, true), DirExists: exists, Links: map[string]string{"1765000000-7/@2": "@7"}}
	if err := Restore(r, snap, opts); err != nil {
		t.Fatal(err)
	}
	r.has(t, "link-window -d -s @7 -t '=schema:2'", "select-window -t '=schema:2'")
	for _, c := range r.calls {
		if strings.HasPrefix(c, "new-window") || strings.Contains(c, "npm") {
			t.Errorf("rebuilt the linked window: %q", c)
		}
	}
}

func TestRestoreLinksARunningFirstWindow(t *testing.T) {
	cases := []struct {
		placeholder string
		want        []string
	}{
		{"0", []string{
			"new-session -d -s schema -x 200 -y 50 -P -F '#{window_index}'",
			"set-option -t '=schema:' @tmuxresume-origin 1765000000",
			"link-window -d -k -s @7 -t '=schema:1'",
			"kill-window -t '=schema:0'",
		}},
		{"1", []string{
			"new-session -d -s schema -x 200 -y 50 -P -F '#{window_index}'",
			"set-option -t '=schema:' @tmuxresume-origin 1765000000",
			"link-window -d -k -s @7 -t '=schema:1'",
		}},
	}
	for _, tc := range cases {
		snap := schema()
		snap.Windows[0].Link = "1765000000-7/@1"
		r := &fakeRunner{replies: map[string][]string{"new-session": {tc.placeholder}}}
		opts := Options{Agents: claude(t, true), DirExists: exists, Links: map[string]string{"1765000000-7/@1": "@7"}}
		if err := Restore(r, snap, opts); err != nil {
			t.Fatal(err)
		}
		if got := r.calls[:len(tc.want)]; !slices.Equal(got, tc.want) {
			t.Errorf("placeholder at %s: calls:\n%s\nwant:\n%s", tc.placeholder, strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
		}
		r.has(t, "select-window -t '=schema:2'")
		for _, c := range r.calls {
			if strings.Contains(c, "claude") {
				t.Errorf("resumed the linked window's agent again: %q", c)
			}
		}
	}
}

func TestRestoreCleansUpWhenLinkingFails(t *testing.T) {
	snap := schema()
	snap.Windows[1].Link = "1765000000-7/@2"
	r := &fakeRunner{base: "1", failOn: "link-window"}
	if err := Restore(r, snap, Options{DirExists: exists, Links: map[string]string{"1765000000-7/@2": "@7"}}); err == nil {
		t.Fatal("expected error")
	}
	if last := r.calls[len(r.calls)-1]; last != "kill-session -t '=schema'" {
		t.Errorf("last call = %q", last)
	}
}

func TestRestoreKeepsLinksWhenItFails(t *testing.T) {
	snap := schema()
	snap.Windows[0].Link = "1765000000-7/@1"
	links := map[string]string{}
	r := &fakeRunner{base: "1", failOn: "new-window"}
	if err := Restore(r, snap, Options{DirExists: exists, Links: links}); err == nil {
		t.Fatal("expected error")
	}
	if len(links) != 0 {
		t.Errorf("links = %v from a session that was removed", links)
	}
}

func TestJoin(t *testing.T) {
	snap := schema()
	snap.Session, snap.Group = "side", "1765000000-7/schema"
	r := &fakeRunner{}
	if err := Join(r, snap, "schema", Options{Agents: claude(t, true)}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"new-session -d -t '=schema' -s side",
		"set-option -t '=side:' @tmuxresume-origin 1765000000",
		"set-option -t '=side:' @tmuxresume-group 1765000000-7/schema",
		"select-window -t '=side:2'",
	}
	if !slices.Equal(r.calls, want) {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(r.calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestJoinWarnsWhenTheCurrentWindowIsGone(t *testing.T) {
	var warnings []string
	r := &fakeRunner{failOn: "select-window"}
	err := Join(r, schema(), "main", Options{Name: "side", Warnf: func(f string, a ...any) { warnings = append(warnings, fmt.Sprintf(f, a...)) }})
	if err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "window 2") {
		t.Errorf("err = %v, warnings = %q", err, warnings)
	}
}

func TestJoinCleansUpOnFailure(t *testing.T) {
	r := &fakeRunner{failOn: "set-option"}
	if err := Join(r, schema(), "main", Options{Name: "side"}); err == nil {
		t.Fatal("expected error")
	}
	if last := r.calls[len(r.calls)-1]; last != "kill-session -t '=side'" {
		t.Errorf("last call = %q", last)
	}
	r = &fakeRunner{failOn: "new-session"}
	if err := Join(r, schema(), "main", Options{Name: "side"}); err == nil || len(r.calls) != 1 {
		t.Errorf("err = %v, calls = %q", err, r.calls)
	}
}

func TestRestoreWaitsForPrompt(t *testing.T) {
	r := &promptRunner{fakeRunner: fakeRunner{base: "0"}, blank: 3}
	if err := Restore(r, schema(), Options{Agents: claude(t, true), DirExists: exists, PromptWait: time.Second}); err != nil {
		t.Fatal(err)
	}
	if r.checks < 4 {
		t.Errorf("checked the prompt %d times, expected to keep polling while the cursor sat at 0,0", r.checks)
	}

	stuck := &promptRunner{fakeRunner: fakeRunner{base: "0"}, blank: 1 << 30}
	start := time.Now()
	if err := Restore(stuck, schema(), Options{Agents: claude(t, true), DirExists: exists, PromptWait: 100 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Error("did not give up on a pane that never draws a prompt")
	}
	stuck.has(t, "send-keys -t %2 -l -- 'npm run dev'")
}

type promptRunner struct {
	fakeRunner
	blank   int
	checks  int
	replies []string
}

func (p *promptRunner) Run(args ...string) (string, error) {
	if args[0] != "display-message" {
		return p.fakeRunner.Run(args...)
	}
	p.checks++
	if len(p.replies) > 0 {
		return p.replies[min(p.checks, len(p.replies))-1], nil
	}
	if p.checks <= p.blank {
		return "0,0,", nil
	}
	return "2,0,", nil
}

func TestRestoreShowsSavedOutputFirst(t *testing.T) {
	s := schema()
	s.Windows[0].Panes[1].ID = "%7"
	s.Windows[1].Panes[0].ID = "%8"
	start := func(p snapshot.Pane, _ bool) []string {
		if p.ID == "" {
			return nil
		}
		return []string{"/bin/tmuxresume", "start-pane", "/state/" + p.ID}
	}
	r := &promptRunner{fakeRunner: fakeRunner{base: "0"}, replies: []string{"0,0,", "5,3,", "0,30,1", "2,30,1"}}
	if err := Restore(r, s, Options{Agents: claude(t, true), DirExists: exists, Start: start}); err != nil {
		t.Fatal(err)
	}
	r.has(t,
		"split-window -d -t %0 -c /work/auth -P -F '#{pane_id}' /bin/tmuxresume start-pane /state/%7",
		"new-window -d -t '=schema:2' -c /work/api -P -F "+shell.Quote("#{window_index}"+tmux.Sep+"#{pane_id}")+" /bin/tmuxresume start-pane /state/%8",
	)
	if r.checks != 4 {
		t.Errorf("checked the prompt %d times; want to wait for the output to be shown and the prompt drawn", r.checks)
	}
}

func TestRestoreStartsPanesAtTheirFinalSize(t *testing.T) {
	var waits []bool
	start := func(_ snapshot.Pane, wait bool) []string {
		waits = append(waits, wait)
		return nil
	}
	r := &fakeRunner{base: "0"}
	if err := Restore(r, schema(), Options{Agents: claude(t, true), DirExists: exists, Start: start}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(waits, []bool{true, true, false}) {
		t.Errorf("waits = %v; want the panes of the split window to wait", waits)
	}
	layout := slices.Index(r.calls, "select-layout -t %0 'b25d,200x50,0,0{100x50,0,0,0,99x50,101,0,1}'")
	for _, pane := range []string{"%0", "%1"} {
		if ready := slices.Index(r.calls, "set-option -p -t "+pane+" @tmuxresume-ready 1"); ready < layout {
			t.Errorf("%s marked ready at call %d, before the layout at %d", pane, ready, layout)
		}
	}
	if slices.Contains(r.calls, "set-option -p -t %2 @tmuxresume-ready 1") {
		t.Error("marked the pane of a single-pane window ready; it never waits")
	}
}

func TestRestoreRefusesUnsafeOrUnknownPrograms(t *testing.T) {
	s := snapshot.Snapshot{Session: "odd", Windows: []snapshot.Window{{Index: 0, Name: "w", Panes: []snapshot.Pane{
		{Index: 0, Cwd: "/w", Program: snapshot.Program{Kind: snapshot.Command, Command: []string{"echo", "hi\nrm -rf ~"}}},
		{Index: 1, Cwd: "/w", Program: snapshot.Program{Kind: snapshot.Agent, Agent: &snapshot.AgentSession{Tool: "someday"}}},
	}}}}
	r := &fakeRunner{base: "0"}
	var warnings []string
	err := Restore(r, s, Options{
		Agents:    claude(t, true),
		DirExists: exists,
		Runs:      func(string) bool { return true },
		Warnf:     func(f string, a ...any) { warnings = append(warnings, fmt.Sprintf(f, a...)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r.calls {
		if strings.HasPrefix(c, "send-keys") {
			t.Errorf("typed into a pane: %s", c)
		}
	}
	if len(warnings) != 2 {
		t.Errorf("warnings = %q", warnings)
	}
}

func TestRestorePacesAgents(t *testing.T) {
	s := schema()
	s.Windows[1].Panes[0].Program = s.Windows[0].Panes[0].Program
	start := time.Now()
	if err := Restore(&fakeRunner{base: "0"}, s, Options{Agents: claude(t, true), DirExists: exists, Pace: 200 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 200*time.Millisecond {
		t.Error("second agent was not held back")
	}
}

func TestRestoreRejectsEmptySnapshot(t *testing.T) {
	if err := Restore(&fakeRunner{}, snapshot.Snapshot{Session: "x"}, Options{Agents: claude(t, true)}); err == nil {
		t.Error("expected error")
	}
}

func TestLayoutSize(t *testing.T) {
	layouts := []string{
		"b25d,200x50,0,0{100x50,0,0,0,99x50,101,0,1}",
		`{"V":2,"L":{"t":"h","w":200,"h":50,"x":0,"y":0,"c":[{"t":"p","w":100,"h":50,"x":0,"y":0,"i":0,"I":"%1"}]}}`,
	}
	for _, l := range layouts {
		if x, y, ok := layoutSize(l); !ok || x != "200" || y != "50" {
			t.Errorf("%s: got %s %s %v", l, x, y, ok)
		}
	}
	for _, bad := range []string{"", "nonsense", "a,bxc,0", "a,-5x10,0", "{", `{"V":2}`} {
		if _, _, ok := layoutSize(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestReopenWindow(t *testing.T) {
	r := &fakeRunner{replies: map[string][]string{"list-windows": {"0\n2\n3"}}}
	w := schema().Windows[1]
	w.Index = 2
	focus, err := ReopenWindow(r, "schema", w, Options{DirExists: exists})
	if err != nil {
		t.Fatal(err)
	}
	r.has(t, "new-window -d -t '=schema:4' -c /work/api -P -F "+shell.Quote("#{window_index}"+tmux.Sep+"#{pane_id}"), "send-keys -t %0 -l -- 'npm run dev'")
	if focus != "%0" {
		t.Errorf("focus = %s", focus)
	}
}

func TestReopenWindowRemovesItOnFailure(t *testing.T) {
	r := &fakeRunner{failOn: "split-window"}
	if _, err := ReopenWindow(r, "schema", schema().Windows[0], Options{DirExists: exists, Agents: claude(t, true)}); err == nil {
		t.Fatal("expected an error")
	}
	r.has(t, "kill-window -t %0")
}

func TestReopenPane(t *testing.T) {
	w := snapshot.Window{ID: "@1", Name: "code", Layout: "lay", Panes: []snapshot.Pane{
		{ID: "%1", Cwd: "/a"}, {ID: "%2", Cwd: "/b", Program: snapshot.Program{Kind: snapshot.Command, Command: []string{"htop"}}}, {ID: "%3", Cwd: "/c"},
	}}
	r := &fakeRunner{panes: 9, replies: map[string][]string{"list-panes": {"%1\n%3", "%1\n%9\n%3"}}}
	pane, err := ReopenPane(r, w, 1, Options{DirExists: exists})
	if err != nil {
		t.Fatal(err)
	}
	if pane != "%9" {
		t.Errorf("pane = %s", pane)
	}
	r.has(t, "split-window -d -t %1 -c /b -P -F '#{pane_id}'", "select-layout -t %9 lay", "set-option -p -t %9 @tmuxresume-ready 1", "send-keys -t %9 -l -- htop", "send-keys -t %9 Enter")

	r = &fakeRunner{panes: 9, replies: map[string][]string{"list-panes": {"%3\n%4", "%9\n%3\n%4"}}}
	if _, err := ReopenPane(r, w, 0, Options{DirExists: exists}); err != nil {
		t.Fatal(err)
	}
	r.has(t, "split-window -d -b -t %3 -c /a -P -F '#{pane_id}'")
	if slices.ContainsFunc(r.calls, func(c string) bool { return strings.HasPrefix(c, "select-layout") }) {
		t.Errorf("changed the layout of a window that has changed since:\n%s", strings.Join(r.calls, "\n"))
	}
}

func TestNeighbour(t *testing.T) {
	panes := []snapshot.Pane{{ID: "%1"}, {ID: "%2"}, {ID: "%3"}, {ID: "%4"}}
	cases := []struct {
		i      int
		open   []string
		target string
		before bool
	}{
		{1, []string{"%1", "%3", "%4"}, "%1", false},
		{2, []string{"%1", "%4"}, "%1", false},
		{0, []string{"%2", "%3"}, "%2", true},
		{1, []string{"%8", "%9"}, "%9", false},
	}
	for _, tc := range cases {
		if target, before := neighbour(panes, tc.i, tc.open); target != tc.target || before != tc.before {
			t.Errorf("neighbour(%d, %v) = %s, %v", tc.i, tc.open, target, before)
		}
	}
}

func TestRestoreLeavesASessionItDidNotCreate(t *testing.T) {
	r := &fakeRunner{failOn: "new-session"}
	if err := Restore(r, schema(), Options{Agents: claude(t, true), DirExists: exists}); err == nil {
		t.Fatal("expected an error")
	}
	if slices.ContainsFunc(r.calls, func(c string) bool { return strings.HasPrefix(c, "kill-session") }) {
		t.Errorf("killed a session someone else created:\n%s", strings.Join(r.calls, "\n"))
	}
}

func TestRestoreQuotesForTheShell(t *testing.T) {
	s := snapshot.Snapshot{Session: "q", Windows: []snapshot.Window{{Name: "w", Panes: []snapshot.Pane{
		{Cwd: "/w", Program: snapshot.Program{Kind: snapshot.Command, Command: []string{"vim", "it's.txt"}}},
	}}}}
	r := &fakeRunner{replies: map[string][]string{"show-options": {"/usr/bin/fish"}}}
	if err := Restore(r, s, Options{DirExists: exists, Agents: []agent.Agent{}, PromptWait: time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	r.has(t, `send-keys -t %0 -l -- 'vim '\''it\'\''s.txt'\'''`)

	var warned string
	r = &fakeRunner{replies: map[string][]string{"show-options": {"/usr/bin/nu"}}}
	o := Options{DirExists: exists, Agents: []agent.Agent{}, PromptWait: time.Millisecond, Warnf: func(f string, a ...any) { warned = fmt.Sprintf(f, a...) }}
	if err := Restore(r, s, o); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(r.calls, func(c string) bool { return strings.HasPrefix(c, "send-keys") }) || !strings.Contains(warned, "nu") {
		t.Errorf("typed a command nu would read differently; warned %q", warned)
	}
}

func TestDryRunDoesNotWaitForPrompts(t *testing.T) {
	start := func(snapshot.Pane, bool) []string { return []string{"/bin/tmuxresume", "start-pane", "/state/x"} }
	began := time.Now()
	var out strings.Builder
	if err := Restore(&DryRun{Out: &out}, schema(), Options{Agents: claude(t, true), DirExists: exists, Start: start}); err != nil {
		t.Fatal(err)
	}
	if time.Since(began) > time.Second || strings.Count(out.String(), "display-message") > 2 {
		t.Errorf("dry run took %v and printed:\n%s", time.Since(began), out.String())
	}
}
