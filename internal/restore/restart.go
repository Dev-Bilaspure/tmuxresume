package restore

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A program is restartable when starting it again only shows something:
// editors, pagers and monitors. Options that run commands or write files
// keep it from being restarted; short options are checked letter by letter.
type restartable struct {
	short string
	long  []string
}

var vim = restartable{short: "cSswWleEuU", long: []string{"--cmd", "--remote", "--headless", "--embed", "--listen"}}

var restartablePrograms = map[string]restartable{
	"vi":      vim,
	"vim":     vim,
	"nvim":    vim,
	"view":    vim,
	"nano":    {},
	"hx":      {},
	"less":    {short: "oO", long: []string{"--log-file", "--LOG-FILE"}},
	"more":    {},
	"man":     {short: "PH", long: []string{"--pager", "--html"}},
	"tail":    {},
	"top":     {},
	"htop":    {},
	"btop":    {},
	"tig":     {},
	"lazygit": {},
}

// Line numbers, searches and less's follow and go-to-end are the only
// startup commands allowed. A search can't contain / or |, after which vim
// would read a command.
var safePlus = regexp.MustCompile(`^\+([0-9,]*|/[^/|]*|[FG])$`)

// Restartable reports whether the command can be started again on restore
// without asking.
func Restartable(args []string) bool {
	if len(args) == 0 {
		return false
	}
	r, ok := restartablePrograms[filepath.Base(args[0])]
	if !ok {
		return false
	}
	for _, arg := range args[1:] {
		switch {
		case arg == "--":
			return true
		case strings.HasPrefix(arg, "+"):
			if !safePlus.MatchString(arg) {
				return false
			}
		case strings.HasPrefix(arg, "--"):
			if slices.ContainsFunc(r.long, func(l string) bool { return strings.HasPrefix(arg, l) }) {
				return false
			}
		case strings.HasPrefix(arg, "-"):
			if strings.ContainsAny(arg[1:], r.short) {
				return false
			}
		}
	}
	return true
}
