//go:build !linux && !darwin

package proc

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
)

func list() ([]Entry, error) {
	return listPS()
}

func args(pid int) ([]string, error) {
	out, err := exec.Command("ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(out)), nil
}

func environ(int) ([]string, error) {
	return nil, errors.New("reading another process's environment isn't supported here")
}
