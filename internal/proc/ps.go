package proc

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

func listPS() ([]Entry, error) {
	out, err := exec.Command("ps", "-A", "-ww", "-o", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	return parsePS(string(out)), nil
}

func parsePS(out string) []Entry {
	var entries []Entry
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil {
			continue
		}
		name := strings.TrimSpace(line)
		for range 2 {
			name = strings.TrimSpace(name[strings.IndexAny(name, " \t"):])
		}
		entries = append(entries, Entry{PID: pid, PPID: ppid, Name: name})
	}
	return entries
}

func argsPS(pid int) ([]string, error) {
	out, err := exec.Command("ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}
