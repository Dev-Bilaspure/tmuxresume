package restore

import "testing"

func TestRestartable(t *testing.T) {
	tests := []struct {
		args []string
		want bool
	}{
		{[]string{"vim", "notes.md"}, true},
		{[]string{"/usr/bin/nvim", "-O", "a.go", "b.go"}, true},
		{[]string{"vim", "+42", "main.go"}, true},
		{[]string{"vim", "+/TODO", "main.go"}, true},
		{[]string{"nano", "+3,5", "file"}, true},
		{[]string{"less", "-R", "+F", "app.log"}, true},
		{[]string{"tail", "-f", "-n", "100", "app.log"}, true},
		{[]string{"man", "tmux"}, true},
		{[]string{"htop"}, true},
		{[]string{"vim", "--", "-c"}, true},
		{[]string{"vim", "-c", "wq", "file"}, false},
		{[]string{"nvim", "-l", "script.lua"}, false},
		{[]string{"vim", "-S", "Session.vim"}, false},
		{[]string{"vim", "-es", "file"}, false},
		{[]string{"vim", "+wq", "file"}, false},
		{[]string{"nvim", "--cmd", "set x", "file"}, false},
		{[]string{"nvim", "--remote-send", "keys"}, false},
		{[]string{"less", "-Ro", "copy", "file"}, false},
		{[]string{"less", "--log-file=copy", "file"}, false},
		{[]string{"less", "+!rm x", "file"}, false},
		{[]string{"vim", "+/x/!touch /tmp/p", "file"}, false},
		{[]string{"vim", "+/x|!id", "file"}, false},
		{[]string{"vim", "-u", "evil.vim", "file"}, false},
		{[]string{"man", "-P", "sh -c x", "ls"}, false},
		{[]string{"npm", "run", "dev"}, false},
		{[]string{"ssh", "host"}, false},
		{nil, false},
	}
	for _, tt := range tests {
		if got := Restartable(tt.args); got != tt.want {
			t.Errorf("Restartable(%q) = %v, want %v", tt.args, got, tt.want)
		}
	}
}
