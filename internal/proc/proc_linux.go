package proc

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func list() ([]Entry, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return listPS()
	}
	var entries []Entry
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if err != nil {
			continue
		}
		if e, err := parseStat(pid, string(stat)); err == nil {
			entries = append(entries, e)
		}
	}
	return entries, nil
}

func parseStat(pid int, stat string) (Entry, error) {
	open, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if open < 0 || end < open {
		return Entry{}, fmt.Errorf("malformed stat for %d", pid)
	}
	rest := strings.Fields(stat[end+1:])
	if len(rest) < 2 {
		return Entry{}, fmt.Errorf("malformed stat for %d", pid)
	}
	ppid, err := strconv.Atoi(rest[1])
	if err != nil {
		return Entry{}, err
	}
	return Entry{PID: pid, PPID: ppid, Name: stat[open+1 : end]}, nil
}

func args(pid int) ([]string, error) {
	return nulSeparated("/proc/" + strconv.Itoa(pid) + "/cmdline")
}

func environ(pid int) ([]string, error) {
	return nulSeparated("/proc/" + strconv.Itoa(pid) + "/environ")
}

func nulSeparated(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b = bytes.TrimRight(b, "\x00")
	if len(b) == 0 {
		return nil, nil
	}
	return strings.Split(string(b), "\x00"), nil
}
