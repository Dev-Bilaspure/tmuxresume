package tmux

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func line(f ...string) string { return strings.Join(f, Sep) }

func TestParsePanes(t *testing.T) {
	out := line("1765340000-77", "$0", "work space", "", "1765350000", "@2", "1", "editor", "on", "c3a,200x50,0,0,1", "1", "0", "1765350100", "%3", "0", "1", "4242", "/home/me/my repo", "zsh", "claude | repo", "4", "7", "120", "1") + "\n"
	panes, err := ParsePanes(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(panes) != 1 {
		t.Fatalf("got %d panes", len(panes))
	}
	p := panes[0]
	if p.Server != "1765340000-77" || p.WindowID != "@2" || p.SessionName != "work space" || p.Origin != "1765350000" || p.WindowIndex != 1 || !p.AutoRename || p.PID != 4242 || p.Path != "/home/me/my repo" || p.Title != "claude | repo" || !p.PaneActive || p.Zoomed || p.Activity != 1765350100 || p.CursorX != 4 || p.CursorY != 7 || p.History != 120 || !p.Alternate {
		t.Errorf("unexpected pane: %+v", p)
	}
}

func TestParsePanesKeepsRestoredOrigin(t *testing.T) {
	out := line("1-1", "$4", "work", "1765000000", "1765350000", "@0", "0", "zsh", "on", "l", "1", "0", "1", "%9", "0", "1", "77", "/", "zsh", "host", "0", "0", "0", "0")
	panes, err := ParsePanes(out)
	if err != nil || panes[0].Origin != "1765000000" {
		t.Errorf("got %+v, %v", panes, err)
	}
}

func TestParsePanesRejectsBadLines(t *testing.T) {
	if _, err := ParsePanes("only" + Sep + "two"); err == nil {
		t.Error("expected error for short line")
	}
	bad := line("1-1", "$0", "s", "", "1", "@0", "x", "w", "1", "l", "1", "0", "1", "%1", "0", "1", "1", "/", "sh", "", "0", "0", "0", "0")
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

func TestRunGivesUpOnAHungServer(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 10\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	c := Client{Bin: bin, Timeout: 100 * time.Millisecond}
	start := time.Now()
	_, err := c.Run("list-panes")
	if err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}
