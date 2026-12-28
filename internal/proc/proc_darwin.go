package proc

import "golang.org/x/sys/unix"

// list names processes as the kernel does, which is how tmux names a pane's
// program. ps shows the first argument instead, which a program can rewrite.
func list() ([]Entry, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return listPS()
	}
	entries := make([]Entry, 0, len(procs))
	for _, p := range procs {
		entries = append(entries, Entry{PID: int(p.Proc.P_pid), PPID: int(p.Eproc.Ppid), Name: unix.ByteSliceToString(p.Proc.P_comm[:])})
	}
	return entries, nil
}

func args(pid int) ([]string, error) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil, err
	}
	args, _, err := parseProcArgs(b)
	return args, err
}

func environ(pid int) ([]string, error) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil, err
	}
	_, env, err := parseProcArgs(b)
	return env, err
}
