package cli

import (
	"os"

	"golang.org/x/term"
)

// style marks up output for a terminal: bold questions, dim explanations and
// coloured marks, using the basic colours each theme defines for itself.
type style bool

// styleFor turns styling on only for a terminal that hasn't asked for plain
// text, so pipes, logs and NO_COLOR users get none.
func styleFor(f *os.File) style {
	return style(term.IsTerminal(int(f.Fd())) && wantsColour())
}

func wantsColour() bool {
	return os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

func (s style) wrap(code, text string) string {
	if !s || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (s style) question(title string, details ...string) string {
	q := "\n" + s.wrap("1", title)
	for _, d := range details {
		q += "\n" + s.wrap("2", d)
	}
	return q
}

func (s style) dim(text string) string  { return s.wrap("2", text) }
func (s style) done(text string) string { return s.wrap("32", "✓") + " " + text }
func (s style) warn(text string) string { return s.wrap("33", "!") + " " + text }
func (s style) bad(text string) string  { return s.wrap("31", "✗") + " " + text }
