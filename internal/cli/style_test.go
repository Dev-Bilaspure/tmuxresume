package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStyle(t *testing.T) {
	plain, colour := style(false), style(true)
	cases := []struct{ got, want string }{
		{plain.question("Go on?", "It's safe."), "\nGo on?\nIt's safe."},
		{plain.done("Saved."), "✓ Saved."},
		{plain.warn("Careful."), "! Careful."},
		{plain.bad("Broken."), "✗ Broken."},
		{plain.dim("quiet"), "quiet"},
		{colour.question("Go on?", "It's safe."), "\n\x1b[1mGo on?\x1b[0m\n\x1b[2mIt's safe.\x1b[0m"},
		{colour.done("Saved."), "\x1b[32m✓\x1b[0m Saved."},
		{colour.warn("Careful."), "\x1b[33m!\x1b[0m Careful."},
		{colour.bad("Broken."), "\x1b[31m✗\x1b[0m Broken."},
		{colour.dim(""), ""},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func TestStyleIsOffWhereColourIsUnwanted(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if styleFor(f) {
		t.Error("styled output going to a file")
	}
	for _, tc := range []struct {
		noColor, term string
		want          bool
	}{
		{"", "xterm-256color", true},
		{"1", "xterm-256color", false},
		{"", "dumb", false},
	} {
		t.Setenv("NO_COLOR", tc.noColor)
		t.Setenv("TERM", tc.term)
		if got := wantsColour(); got != tc.want {
			t.Errorf("NO_COLOR=%q TERM=%q: wantsColour = %v", tc.noColor, tc.term, got)
		}
	}
}
