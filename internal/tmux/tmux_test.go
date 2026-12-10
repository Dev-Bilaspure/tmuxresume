package tmux

import (
	"strings"
	"testing"
)

func line(f ...string) string { return strings.Join(f, Sep) }

func TestParsePanes(t *testing.T) {
	out := line("$0", "work space", "", "1765350000", "1", "editor", "on", "c3a,200x50,0,0,1", "1", "0", "%3", "0", "1", "4242", "/home/me/my repo", "zsh", "claude | repo") + "\n"
	panes, err := ParsePanes(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(panes) != 1 {
		t.Fatalf("got %d panes", len(panes))
	}
	p := panes[0]
	if p.SessionName != "work space" || p.Origin != "1765350000" || p.WindowIndex != 1 || !p.AutoRename || p.PID != 4242 || p.Path != "/home/me/my repo" || p.Title != "claude | repo" || !p.PaneActive || p.Zoomed {
		t.Errorf("unexpected pane: %+v", p)
	}
}

func TestParsePanesKeepsRestoredOrigin(t *testing.T) {
	out := line("$4", "work", "1765000000", "1765350000", "0", "zsh", "on", "l", "1", "0", "%9", "0", "1", "77", "/", "zsh", "host")
	panes, err := ParsePanes(out)
	if err != nil || panes[0].Origin != "1765000000" {
		t.Errorf("got %+v, %v", panes, err)
	}
}

func TestParsePanesRejectsBadLines(t *testing.T) {
	if _, err := ParsePanes("only" + Sep + "two"); err == nil {
		t.Error("expected error for short line")
	}
	bad := line("$0", "s", "", "1", "x", "w", "1", "l", "1", "0", "%1", "0", "1", "1", "/", "sh", "")
	if _, err := ParsePanes(bad); err == nil {
		t.Error("expected error for non-numeric index")
	}
}

func TestLabel(t *testing.T) {
	cases := []struct {
		c    Client
		want string
	}{
		{Client{}, "default"},
		{Client{Name: "work"}, "work"},
		{Client{Socket: "/tmp/tmux-501/default"}, "default"},
	}
	for _, tc := range cases {
		if got := tc.c.Label(); got != tc.want {
			t.Errorf("%+v: got %s, want %s", tc.c, got, tc.want)
		}
	}
}
