package restore

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/Dev-Bilaspure/tmuxresume/internal/shell"
)

type DryRun struct {
	Out   io.Writer
	panes int
}

func (d *DryRun) Run(args ...string) (string, error) {
	fmt.Fprintln(d.Out, "tmux", shell.Join(args))
	f := slices.Index(args, "-F")
	if f < 0 || f+1 >= len(args) {
		return "", nil
	}
	index := "0"
	if t := slices.Index(args, "-t"); t >= 0 && args[0] == "new-window" {
		index = args[t+1][strings.LastIndexByte(args[t+1], ':')+1:]
	}
	id := fmt.Sprintf("%%%d", d.panes)
	d.panes++
	return strings.NewReplacer("#{window_index}", index, "#{pane_id}", id).Replace(args[f+1]), nil
}
