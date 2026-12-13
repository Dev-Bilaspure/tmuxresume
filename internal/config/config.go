package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Track   []string `toml:"track"`
	Ignore  []string `toml:"ignore"`
	Watch   Watch    `toml:"watch"`
	Restore Restore  `toml:"restore"`
	Picker  Picker   `toml:"picker"`
}

type Watch struct {
	Interval time.Duration `toml:"interval"`
	Grace    time.Duration `toml:"grace"`
	History  int           `toml:"history"`
}

type Restore struct {
	Run        []string `toml:"run"`
	OnStart    bool     `toml:"on_start"`
	Scrollback int      `toml:"scrollback"`
}

type Picker struct {
	Key string `toml:"key"`
}

func Default() Config {
	return Config{
		Track:  []string{"*"},
		Watch:  Watch{Interval: 2 * time.Second, Grace: 15 * time.Second, History: 20},
		Picker: Picker{Key: "R"},
	}
}

func Path() string {
	if p := os.Getenv("TMUXRESUME_CONFIG"); p != "" {
		return p
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "tmuxresume", "config.toml")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "tmuxresume", "config.toml")
}

func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if _, err := toml.Decode(string(data), &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.Watch.Interval < 500*time.Millisecond {
		return cfg, fmt.Errorf("%s: watch.interval must be at least 500ms", path)
	}
	if cfg.Restore.Scrollback < 0 {
		return cfg, fmt.Errorf("%s: restore.scrollback must be a number of lines, or 0 for none", path)
	}
	return cfg, nil
}

func (c Config) Tracks(session string) bool {
	return matchAny(c.Track, session) && !matchAny(c.Ignore, session)
}

func (c Config) Runs(command string) bool {
	return matchAny(c.Restore.Run, command)
}

func (c Config) TracksAll() bool {
	return slices.Contains(c.Track, "*")
}

func matchAny(patterns []string, s string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return Match(p, s) })
}

func Match(pattern, s string) bool {
	expr := regexp.QuoteMeta(pattern)
	expr = strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(expr)
	return regexp.MustCompile("^" + expr + "$").MatchString(s)
}

// Template is the file init writes: every setting with its default, commented
// out, so the file itself shows what can be changed.
const Template = `# tmuxresume settings. Each one is shown commented out, with its default;
# remove the # in front of a setting to change it. Changes apply without
# restarting tmux, except to watch.interval.

# Sessions to record, by name or glob such as "work-*". tmuxresume track
# and untrack edit these for you.
# track = ["*"]
# ignore = []

[watch]
# How often to look for changes.
# interval = "2s"
# How long a removal must last before it's saved, so a shutdown closing
# everything one by one doesn't overwrite your sessions.
# grace = "15s"
# Recent snapshots to keep, besides hourly and daily ones.
# history = 20

[restore]
# Bring saved sessions back whenever tmux starts. This also starts the
# Claude Code, Codex and OpenCode sessions they had open.
# on_start = false
# Commands to start on restore instead of just typing, such as "npm run dev".
# run = []
# Lines of output each pane brings back; 0 is off. The output is kept on
# disk and can include secrets that were printed.
# scrollback = 0

[picker]
# prefix + this key opens the session picker; "" for none.
# key = "R"
`

var tableHeader = regexp.MustCompile(`^\s*\[`)

func assignment(key string) (live, example *regexp.Regexp) {
	k := regexp.QuoteMeta(key)
	return regexp.MustCompile(`^\s*` + k + `\s*=`), regexp.MustCompile(`^\s*#\s*` + k + `\s*=`)
}

// SetList rewrites a top-level `key = [...]` line, or its commented example,
// in place so the rest of the user's file, comments included, survives.
func SetList(content, key string, values []string) (string, error) {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = strconv.Quote(v)
	}
	line := fmt.Sprintf("%s = [%s]", key, strings.Join(quoted, ", "))

	lines := strings.Split(content, "\n")
	live, example := assignment(key)
	at := -1
	for i, l := range lines {
		if tableHeader.MatchString(l) {
			break
		}
		if live.MatchString(l) {
			if strings.Count(l, "[") != strings.Count(l, "]") {
				return "", fmt.Errorf("%q spans several lines; edit it by hand", key)
			}
			lines[i] = line
			return strings.Join(lines, "\n"), nil
		}
		if at < 0 && example.MatchString(l) {
			at = i
		}
	}
	if at >= 0 {
		lines[at] = line
		return strings.Join(lines, "\n"), nil
	}
	if content == "" {
		return line + "\n", nil
	}
	return line + "\n" + content, nil
}

// Set writes `key = value` into [table], replacing an existing assignment or
// its commented example, or adding the key, and the table if need be, while
// keeping the rest of the file.
func Set(content, table, key, value string) string {
	line := key + " = " + value
	header := regexp.MustCompile(`^\s*\[\s*` + regexp.QuoteMeta(table) + `\s*\]`)
	live, example := assignment(key)
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		if !header.MatchString(l) {
			continue
		}
		at := -1
		for j := i + 1; j < len(lines) && !tableHeader.MatchString(lines[j]); j++ {
			if live.MatchString(lines[j]) {
				lines[j] = line
				return strings.Join(lines, "\n")
			}
			if at < 0 && example.MatchString(lines[j]) {
				at = j
			}
		}
		if at >= 0 {
			lines[at] = line
			return strings.Join(lines, "\n")
		}
		return strings.Join(slices.Insert(lines, i+1, line), "\n")
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if content != "" {
		content += "\n"
	}
	return content + "[" + table + "]\n" + line + "\n"
}
