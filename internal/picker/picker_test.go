package picker

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

var rows = []string{"dev  4 windows", "web  3 windows", "notes  1 window"}

func TestRun(t *testing.T) {
	tests := []struct {
		keys string
		want int
		ok   bool
	}{
		{"\r", 0, true},
		{"j\r", 1, true},
		{"\x1b[B\x1b[B\r", 2, true},
		{"\x1bOB\r", 1, true},
		{"jjjj\r", 2, true},
		{"jjk\r", 1, true},
		{"\x1b[A\r", 0, true},
		{"\x0e\x0e\x10\r", 1, true},
		{"x\x1b[C\r", 0, true},
		{"j\x1b", 0, false},
		{"jq", 0, false},
		{"\x03", 0, false},
		{"j", 0, false},
	}
	for _, tt := range tests {
		var out bytes.Buffer
		got, ok := Picker{Prompt: "Resume which session?", Rows: rows}.Run(strings.NewReader(tt.keys), &out)
		if got != tt.want || ok != tt.ok {
			t.Errorf("keys %q: got %d %v, want %d %v", tt.keys, got, ok, tt.want, tt.ok)
		}
		if !strings.HasSuffix(out.String(), "\x1b[J\x1b[?25h") {
			t.Errorf("keys %q: picker not erased: %q", tt.keys, out.String())
		}
	}
}

func TestRunEmpty(t *testing.T) {
	if _, ok := (Picker{}).Run(strings.NewReader("j\r"), &bytes.Buffer{}); ok {
		t.Error("picked from an empty list")
	}
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestLines(t *testing.T) {
	p := Picker{Prompt: "Pick", Rows: rows}
	got := ansi.ReplaceAllString(strings.Join(p.lines(1, 0), "\n"), "")
	want := strings.Join([]string{
		" Pick",
		"  dev  4 windows  ",
		"  web  3 windows  ",
		"  notes  1 window ",
		" " + footer,
	}, "\n")
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(p.lines(1, 0)[2], "\x1b[7m") {
		t.Error("selected row not highlighted")
	}
}

func TestScroll(t *testing.T) {
	p := Picker{Prompt: "Pick", Rows: rows, Height: 4}
	var out bytes.Buffer
	if i, _ := p.Run(strings.NewReader("jj\r"), &out); i != 2 {
		t.Fatalf("picked %d", i)
	}
	lines := p.lines(2, 1)
	if len(lines) != 4 || !strings.Contains(lines[1], "web") || !strings.Contains(lines[3], "3/3") {
		t.Errorf("scrolled view: %q", lines)
	}
}

func TestFit(t *testing.T) {
	p := Picker{Prompt: "Resume which session?", Rows: rows, Width: 12}
	for _, l := range p.lines(0, 0) {
		if n := width(ansi.ReplaceAllString(l, "")); n > 11 {
			t.Errorf("line %q is %d wide in a 12-column terminal", l, n)
		}
	}
	w, h := p.Size()
	if w != 35 || h != 5 {
		t.Errorf("size %dx%d", w, h)
	}
}
