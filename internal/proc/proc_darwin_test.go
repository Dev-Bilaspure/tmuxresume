package proc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListNamesProcessesAsTheKernelDoes(t *testing.T) {
	entries, err := list()
	if err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()
	name := filepath.Base(self)
	for _, e := range entries {
		if e.PID != os.Getpid() {
			continue
		}
		if e.PPID != os.Getppid() || e.Name != name[:min(len(name), 16)] {
			t.Errorf("got %+v, want parent %d and name %q", e, os.Getppid(), name)
		}
		return
	}
	t.Errorf("this process (%d) is not listed", os.Getpid())
}
