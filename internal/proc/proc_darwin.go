package proc

import "golang.org/x/sys/unix"

func list() ([]Entry, error) {
	return listPS()
}

func args(pid int) ([]string, error) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil, err
	}
	a, _, err := parseProcArgs(b)
	return a, err
}

func environ(pid int) ([]string, error) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil, err
	}
	_, env, err := parseProcArgs(b)
	return env, err
}
