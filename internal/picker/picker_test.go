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

func TestHeadings(t *testing.T) {
	p := Picker{Prompt: "Pick", Rows: []string{"dev", "web", "api window"}, Headings: map[int]string{2: "Closed recently"}}
	got := ansi.ReplaceAllString(strings.Join(p.lines(2, 0), "\n"), "")
	want := strings.Join([]string{
		" Pick",
		"  dev        ",
		"  web        ",
		"",
		" Closed recently",
		"  api window ",
		" " + footer,
	}, "\n")
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if i, ok := p.Run(strings.NewReader("jj\r"), &bytes.Buffer{}); i != 2 || !ok {
		t.Errorf("picked %d %v", i, ok)
	}
	if w, h := p.Size(); w != 35 || h != 7 {
		t.Errorf("size %dx%d", w, h)
	}
}

func TestScrollShowsHeadings(t *testing.T) {
	p := Picker{Prompt: "Pick", Rows: []string{"a", "b", "c", "d"}, Headings: map[int]string{2: "More"}, Height: 5}
	top := 0
	for cur := range 4 {
		top = p.scroll(cur, top)
	}
	if top != 3 {
		t.Errorf("scrolled to %d going down", top)
	}
	if top = p.scroll(2, top); top != 2 {
		t.Errorf("scrolled to %d at the first row under a heading", top)
	}
	if lines := ansi.ReplaceAllString(strings.Join(p.lines(2, top), "\n"), ""); !strings.Contains(lines, "More") {
		t.Errorf("heading not in view:\n%s", lines)
	}
	if top = p.scroll(1, top); top != 1 {
		t.Errorf("scrolled to %d going back up", top)
	}
}

func TestWideCharacters(t *testing.T) {
	p := Picker{Prompt: "Pick", Rows: []string{"仕事  2 windows", "web  1 window"}, Width: 14}
	for _, l := range p.lines(0, 0) {
		if n := width(ansi.ReplaceAllString(l, "")); n > 13 {
			t.Errorf("line %q is %d columns wide in a 14-column terminal", l, n)
		}
	}
	if w, _ := (Picker{Rows: []string{"仕事"}}).Size(); w != 35 {
		t.Errorf("size %d", w)
	}
	if width("仕事") != 4 {
		t.Errorf("width(仕事) = %d", width("仕事"))
	}
}
