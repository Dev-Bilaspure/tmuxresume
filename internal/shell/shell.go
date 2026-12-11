package shell

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// safe words need no quotes in any shell. zsh expands a leading =.
var safe = regexp.MustCompile(`^[A-Za-z0-9_@%+:,./-][A-Za-z0-9_@%+=:,./-]*$`)

func Quote(s string) string {
	if safe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// For quotes args to be typed into the given shell. It reports false when it
// doesn't know how to quote them for that shell.
func For(shell string, args []string) (string, bool) {
	quoted := make([]string, len(args))
	for i, a := range args {
		switch name := filepath.Base(shell); {
		case safe.MatchString(a):
			quoted[i] = a
		case name == "fish":
			quoted[i] = "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(a) + "'"
		case posix[name] || name == "." || name == "":
			quoted[i] = Quote(a)
		case strings.ContainsAny(a, `'\!`):
			return "", false
		default:
			quoted[i] = "'" + a + "'"
		}
	}
	return strings.Join(quoted, " "), true
}

func Join(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = Quote(a)
	}
	return strings.Join(quoted, " ")
}

var posix = map[string]bool{"sh": true, "bash": true, "zsh": true, "ksh": true, "mksh": true, "dash": true}

var shells = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true, "ksh": true, "mksh": true,
	"dash": true, "tcsh": true, "csh": true, "nu": true, "xonsh": true, "elvish": true, "pwsh": true,
}

func IsShell(name string) bool {
	return shells[name]
}

// RunsScript reports whether a shell's command line gives it a script or a
// command to run, rather than leaving it at a prompt.
func RunsScript(args []string) bool {
	for i := 1; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-c":
			return true
		case a == "--":
			return i+1 < len(args)
		case slices.Contains(valueOptions, a):
			i++
		case !strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "+"):
			return true
		}
	}
	return false
}

var valueOptions = []string{"-o", "+o", "-O", "+O", "--rcfile", "--init-file", "-C", "--init-command"}
