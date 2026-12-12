package picker

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/mattn/go-runewidth"
)

const footer = "↑↓ move  enter select  esc cancel"

// Picker asks the user to choose one of Rows. Headings are shown above the
// row of the same index. Width and Height are the terminal's size; zero
// means unknown.
type Picker struct {
	Prompt   string
	Rows     []string
	Headings map[int]string
	Width    int
	Height   int
	Remove   *Removal
}

// A Removal lets the user remove rows with x. Check returns the question to
// ask about a row, or why the row can't be removed. Do removes it once the
// user answers y; an error is shown and the row stays.
type Removal struct {
	Label string
	Check func(row int) (text string, ok bool)
	Do    func(row int) error
}

type entry struct {
	text string
	row  int
}

// Run draws the picker on out and reads keys from in, a terminal in raw mode.
// It returns the index of the chosen row, or false if the user cancelled.
func (p Picker) Run(in io.Reader, out io.Writer) (int, bool) {
	p.Rows, p.Headings = slices.Clone(p.Rows), maps.Clone(p.Headings)
	keys := bufio.NewReader(in)
	cur, top, drawn := 0, 0, 0
	note, asking := "", false
	fmt.Fprint(out, "\x1b[?25l")
	defer func() { fmt.Fprint(out, erase(drawn)+"\x1b[?25h") }()
	for {
		lines := p.lines(cur, top, note)
		fmt.Fprint(out, erase(drawn)+strings.Join(lines, "\r\n"))
		drawn = len(lines)
		k := readKey(keys)
		switch {
		case asking:
			note, asking = "", false
			if k == yes {
				note = p.removeRow(cur)
				if len(p.Rows) == 0 {
					return 0, false
				}
				cur = min(cur, len(p.Rows)-1)
			}
		case k == up:
			note, cur = "", max(cur-1, 0)
		case k == down:
			note, cur = "", min(cur+1, max(len(p.Rows)-1, 0))
		case k == enter:
			return cur, len(p.Rows) > 0
		case k == cancel:
			return 0, false
		case k == remove && p.Remove != nil && len(p.Rows) > 0:
			note, asking = p.Remove.Check(cur)
		default:
			note = ""
		}
		top = p.scroll(cur, top)
	}
}

// removeRow takes row i out once Do has removed it, and returns what to tell
// the user if it couldn't.
func (p *Picker) removeRow(i int) string {
	if err := p.Remove.Do(i); err != nil {
		return err.Error()
	}
	p.Rows = slices.Delete(p.Rows, i, i+1)
	headings := map[int]string{}
	for at, h := range p.Headings {
		if at > i {
			at--
		}
		headings[at] = h
	}
	p.Headings = headings
	return ""
}

// hint is the footer for row cur, which names the remove key only where it
// works.
func (p Picker) hint(cur int) string {
	if p.Remove == nil || len(p.Rows) == 0 {
		return footer
	}
	if _, ok := p.Remove.Check(cur); !ok {
		return footer
	}
	return strings.Replace(footer, "  esc", "  x "+p.Remove.Label+"  esc", 1)
}

// Size is the room the picker needs to show every row.
func (p Picker) Size() (w, h int) {
	w = max(width(p.Prompt), width(footer)) + 2
	if p.Remove != nil {
		w += width("x " + p.Remove.Label + "  ")
		for i := range p.Rows {
			text, _ := p.Remove.Check(i)
			w = max(w, width(text)+3)
		}
	}
	for _, r := range p.Rows {
		w = max(w, width(r)+4)
	}
	for _, h := range p.Headings {
		w = max(w, width(h)+2)
	}
	return w, len(p.body()) + 2
}

// body is what goes between the prompt and the footer: the rows, with their
// headings. Headings have a row of -1.
func (p Picker) body() []entry {
	var body []entry
	for i, r := range p.Rows {
		if h, ok := p.Headings[i]; ok {
			if i > 0 {
				body = append(body, entry{"", -1})
			}
			body = append(body, entry{h, -1})
		}
		body = append(body, entry{r, i})
	}
	return body
}

// scroll returns the first line to show so that row cur, and the heading
// above it, are in view.
func (p Picker) scroll(cur, top int) int {
	at := slices.IndexFunc(p.body(), func(e entry) bool { return e.row == cur })
	if at < 0 {
		return 0
	}
	first := at
	if _, ok := p.Headings[cur]; ok {
		first -= min(cur, 1) + 1
	}
	return max(min(top, first), at-p.visible()+1)
}

func (p Picker) visible() int {
	if p.Height <= 2 {
		return max(len(p.body()), 1)
	}
	return p.Height - 2
}

func (p Picker) lines(cur, top int, note string) []string {
	rowWidth := 0
	for _, r := range p.Rows {
		rowWidth = max(rowWidth, width(r))
	}
	body := p.body()
	end := min(top+p.visible(), len(body))
	lines := []string{" " + p.Prompt}
	for _, e := range body[top:end] {
		if e.row < 0 {
			lines = append(lines, strings.TrimRight(p.fit(" "+e.text, 0), " "))
			continue
		}
		row := " " + e.text + strings.Repeat(" ", rowWidth-width(e.text)) + " "
		if e.row == cur {
			row = "\x1b[7m" + p.fit(row, 1) + "\x1b[0m"
		} else {
			row = p.fit(row, 1)
		}
		lines = append(lines, " "+row)
	}
	if note != "" {
		lines = append(lines, " "+p.fit(note, 1))
		lines[0] = p.fit(lines[0], 0)
		return lines
	}
	hint := p.hint(cur)
	if top > 0 || end < len(body) {
		hint += fmt.Sprintf("  %d/%d", cur+1, len(p.Rows))
	}
	lines = append(lines, " \x1b[2m"+p.fit(hint, 1)+"\x1b[0m")
	lines[0] = p.fit(lines[0], 0)
	return lines
}

// fit cuts s so that it, after indent columns, never reaches the last column
// of the terminal, where a write would wrap.
func (p Picker) fit(s string, indent int) string {
	room := p.Width - indent - 1
	if p.Width == 0 || width(s) <= room {
		return s
	}
	if room <= 0 {
		return ""
	}
	return runewidth.Truncate(s, room, "")
}

// width is how many columns s takes in a terminal, where CJK characters and
// most emoji take two.
func width(s string) int { return runewidth.StringWidth(s) }

func erase(lines int) string {
	if lines == 0 {
		return ""
	}
	s := "\r"
	if lines > 1 {
		s = fmt.Sprintf("\x1b[%dA\r", lines-1)
	}
	return s + "\x1b[J"
}

type key int

const (
	other key = iota
	up
	down
	enter
	cancel
	remove
	yes
)

func readKey(r *bufio.Reader) key {
	b, err := r.ReadByte()
	if err != nil {
		return cancel
	}
	switch b {
	case '\r', '\n':
		return enter
	case 'k', 0x10:
		return up
	case 'j', 0x0e:
		return down
	case 'q', 0x03, 0x04:
		return cancel
	case 'x':
		return remove
	case 'y', 'Y':
		return yes
	case 0x1b:
		if r.Buffered() == 0 {
			return cancel
		}
		if next, _ := r.ReadByte(); next != '[' && next != 'O' {
			_ = r.UnreadByte()
			return cancel
		}
		for {
			c, err := r.ReadByte()
			if err != nil {
				return cancel
			}
			if c >= 0x40 && c <= 0x7e {
				switch c {
				case 'A':
					return up
				case 'B':
					return down
				}
				return other
			}
		}
	}
	return other
}
