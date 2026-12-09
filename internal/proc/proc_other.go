//go:build !linux && !darwin

package proc

func list() ([]Entry, error) {
	return listPS()
}

func args(pid int) ([]string, error) {
	return argsPS(pid)
}
