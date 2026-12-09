package proc

import "testing"

func TestParseStat(t *testing.T) {
	e, err := parseStat(42, "42 (tmux: server) S 1 42 42 0 -1")
	if err != nil {
		t.Fatal(err)
	}
	if e.PPID != 1 || e.Name != "tmux: server" {
		t.Errorf("got %+v", e)
	}
}
