package shell

import "testing"

func TestQuote(t *testing.T) {
	cases := map[string]string{
		"plain":          "plain",
		"/usr/local/bin": "/usr/local/bin",
		"two words":      "'two words'",
		"it's":           `'it'\''s'`,
		"":               "''",
		"$HOME":          "'$HOME'",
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
