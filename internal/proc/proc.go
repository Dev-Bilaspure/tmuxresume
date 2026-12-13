package proc

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Entry struct {
	PID  int
	PPID int
	Name string
}

type Table struct {
	names    map[int]string
	children map[int][]int
	args     func(pid int) ([]string, error)
}

func Load() (*Table, error) {
	entries, err := list()
	if err != nil {
		return nil, err
	}
	return NewTable(entries, args), nil
}

func NewTable(entries []Entry, args func(int) ([]string, error)) *Table {
	t := &Table{names: map[int]string{}, children: map[int][]int{}, args: args}
	for _, e := range entries {
		t.names[e.PID] = e.Name
		if e.PPID != e.PID {
			t.children[e.PPID] = append(t.children[e.PPID], e.PID)
		}
	}
	for _, kids := range t.children {
		slices.Sort(kids)
	}
	return t
}

func (t *Table) Children(pid int) []int {
	return t.children[pid]
}

// Descendants lists the processes under pid, nearest first. A pid reused
// while the table was read can't send it round in circles.
func (t *Table) Descendants(pid int) []int {
	var out []int
	seen := map[int]bool{pid: true}
	queue := slices.Clone(t.children[pid])
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
		queue = append(queue, t.children[p]...)
	}
	return out
}

func (t *Table) Name(pid int) string {
	if t.names[pid] == "" {
		return ""
	}
	return strings.TrimPrefix(filepath.Base(t.names[pid]), "-")
}

func (t *Table) Args(pid int) []string {
	a, err := t.args(pid)
	if err != nil || len(a) == 0 {
		if name := t.Name(pid); name != "" {
			return []string{name}
		}
		return nil
	}
	return untitled(a)
}

// untitled undoes a process title. A program that sets one, as npm does,
// writes its whole command line over its first argument and blanks the rest.
func untitled(args []string) []string {
	if !strings.Contains(args[0], " ") || slices.ContainsFunc(args[1:], func(a string) bool { return a != "" }) {
		return args
	}
	if _, err := os.Stat(args[0]); err == nil {
		return args
	}
	return strings.Fields(args[0])
}
