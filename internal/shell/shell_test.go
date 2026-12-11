package shell

import (
	"strings"
	"testing"
)

func TestQuote(t *testing.T) {
	cases := map[string]string{
		"plain":          "plain",
		"/usr/local/bin": "/usr/local/bin",
		"two words":      "'two words'",
		"it's":           `'it'\''s'`,
		"":               "''",
		"$HOME":          "'$HOME'",
		"=foo":           "'=foo'",
		"--model=opus":   "--model=opus",
	}
	for in, want := range cases {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestJoin(t *testing.T) {
	got := Join([]string{"npm", "run", "dev server"})
	if want := "npm run 'dev server'"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestFor(t *testing.T) {
	args := []string{"vim", "it's", `C:\dir`, "plain words"}
	cases := []struct {
		shell, want string
		ok          bool
	}{
		{"/bin/zsh", `vim 'it'\''s' 'C:\dir' 'plain words'`, true},
		{"/usr/bin/fish", `vim 'it\'s' 'C:\\dir' 'plain words'`, true},
		{"", `vim 'it'\''s' 'C:\dir' 'plain words'`, true},
		{"/usr/bin/nu", "", false},
	}
	for _, tc := range cases {
		if got, ok := For(tc.shell, args); got != tc.want || ok != tc.ok {
			t.Errorf("For(%s) = %s, %v; want %s, %v", tc.shell, got, ok, tc.want, tc.ok)
		}
	}
	if got, ok := For("/usr/bin/nu", []string{"npm", "run", "dev server"}); !ok || got != "npm run 'dev server'" {
		t.Errorf("plain words in nu: %s, %v", got, ok)
	}
}

func TestRunsScript(t *testing.T) {
	cases := map[string]bool{
		"-zsh":                      false,
		"bash":                      false,
		"zsh -l":                    false,
		"bash --rcfile /tmp/nix.rc": false,
		"fish -C cd_to_project":     false,
		"bash ./server.sh":          true,
		"sh -e deploy.sh":           true,
		"sh -c make":                true,
		"bash -o vi":                false,
	}
	for line, want := range cases {
		if got := RunsScript(strings.Fields(line)); got != want {
			t.Errorf("RunsScript(%q) = %v", line, got)
		}
	}
}
