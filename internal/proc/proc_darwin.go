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
	return parseProcArgs(b)
}
