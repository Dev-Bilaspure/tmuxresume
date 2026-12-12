package picker

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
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
	got := ansi.ReplaceAllString(strings.Join(p.lines(1, 0, ""), "\n"), "")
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
	if !strings.Contains(p.lines(1, 0, "")[2], "\x1b[7m") {
		t.Error("selected row not highlighted")
	}
}

func TestScroll(t *testing.T) {
	p := Picker{Prompt: "Pick", Rows: rows, Height: 4}
	var out bytes.Buffer
	if i, _ := p.Run(strings.NewReader("jj\r"), &out); i != 2 {
		t.Fatalf("picked %d", i)
	}
	lines := p.lines(2, 1, "")
	if len(lines) != 4 || !strings.Contains(lines[1], "web") || !strings.Contains(lines[3], "3/3") {
		t.Errorf("scrolled view: %q", lines)
	}
}

func TestFit(t *testing.T) {
	p := Picker{Prompt: "Resume which session?", Rows: rows, Width: 12}
	for _, l := range p.lines(0, 0, "") {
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
	got := ansi.ReplaceAllString(strings.Join(p.lines(2, 0, ""), "\n"), "")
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
	if lines := ansi.ReplaceAllString(strings.Join(p.lines(2, top, ""), "\n"), ""); !strings.Contains(lines, "More") {
		t.Errorf("heading not in view:\n%s", lines)
	}
	if top = p.scroll(1, top); top != 1 {
		t.Errorf("scrolled to %d going back up", top)
	}
}

func TestWideCharacters(t *testing.T) {
	p := Picker{Prompt: "Pick", Rows: []string{"仕事  2 windows", "web  1 window"}, Width: 14}
	for _, l := range p.lines(0, 0, "") {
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

func removal(removed *[]int, ok func(int) bool, fail error) *Removal {
	return &Removal{
		Label: "forget",
		Check: func(row int) (string, bool) {
			if !ok(row) {
				return fmt.Sprintf("row %d can't go", row), false
			}
			return fmt.Sprintf("Forget row %d? y/n", row), true
		},
		Do: func(row int) error {
			if fail != nil {
				return fail
			}
			*removed = append(*removed, row)
			return nil
		},
	}
}

func TestRemove(t *testing.T) {
	cases := []struct {
		name    string
		keys    string
		ok      func(int) bool
		fail    error
		removed []int
		chosen  int
		picked  bool
		shows   string
	}{
		{"x then y removes the row", "xy\r", func(int) bool { return true }, nil, []int{0}, 0, true, "Forget row 0? y/n"},
		{"anything but y keeps it", "xn\r", func(int) bool { return true }, nil, nil, 0, true, "Forget row 0? y/n"},
		{"esc at the question keeps it", "x\x1bj\r", func(int) bool { return true }, nil, nil, 1, true, ""},
		{"a row that can't go says why", "x\r", func(int) bool { return false }, nil, nil, 0, true, "row 0 can't go"},
		{"a failure is shown and the row stays", "xy\r", func(int) bool { return true }, errors.New("busy"), nil, 0, true, "busy"},
		{"removing every row closes the picker", "xyxyxy", func(int) bool { return true }, nil, []int{0, 0, 0}, 0, false, ""},
		{"the cursor stays on the next row", "jjxy\r", func(int) bool { return true }, nil, []int{2}, 1, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var removed []int
			var out bytes.Buffer
			p := Picker{Prompt: "Pick", Rows: slices.Clone(rows), Remove: removal(&removed, tc.ok, tc.fail)}
			i, ok := p.Run(strings.NewReader(tc.keys), &out)
			if !slices.Equal(removed, tc.removed) || i != tc.chosen || ok != tc.picked {
				t.Errorf("removed %v, chose %d %v", removed, i, ok)
			}
			if tc.shows != "" && !strings.Contains(out.String(), tc.shows) {
				t.Errorf("never showed %q", tc.shows)
			}
		})
	}
}

func TestRemoveKeepsHeadingsInPlace(t *testing.T) {
	var removed []int
	p := Picker{
		Prompt: "Pick", Rows: []string{"dev", "web", "api window"}, Headings: map[int]string{2: "Closed recently"},
		Remove: removal(&removed, func(row int) bool { return row < 2 }, nil),
	}
	var out bytes.Buffer
	if i, ok := p.Run(strings.NewReader("xyj\r"), &out); i != 1 || !ok {
		t.Fatalf("chose %d %v", i, ok)
	}
	last := out.String()[strings.LastIndex(out.String(), "Pick"):]
	if !strings.Contains(last, "web") || strings.Index(last, "Closed recently") > strings.Index(last, "api window") || strings.Contains(last, "dev") {
		t.Errorf("after removing dev:\n%s", ansi.ReplaceAllString(last, ""))
	}
}

func TestFooterNamesTheRemoveKeyWhereItWorks(t *testing.T) {
	var removed []int
	p := Picker{Prompt: "Pick", Rows: rows, Remove: removal(&removed, func(row int) bool { return row == 1 }, nil)}
	if strings.Contains(strings.Join(p.lines(0, 0, ""), "\n"), "x forget") {
		t.Error("offered x on a row it can't remove")
	}
	if !strings.Contains(strings.Join(p.lines(1, 0, ""), "\n"), "↑↓ move  enter select  x forget  esc cancel") {
		t.Error("didn't offer x on a row it can remove")
	}
	if w, _ := p.Size(); w < width("↑↓ move  enter select  x forget  esc cancel")+2 {
		t.Errorf("size %d leaves no room for the longer footer", w)
	}
}

func TestSizeFitsTheQuestion(t *testing.T) {
	var removed []int
	p := Picker{Prompt: "Pick", Rows: []string{"a"}, Remove: removal(&removed, func(int) bool { return true }, nil)}
	p.Remove.Check = func(int) (string, bool) { return "Forget a-session-with-a-long-name and its history?  y/n", true }
	if w, _ := p.Size(); w < width("Forget a-session-with-a-long-name and its history?  y/n")+3 {
		t.Errorf("size %d cuts the question short", w)
	}
}
