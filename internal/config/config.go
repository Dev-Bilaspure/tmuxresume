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

var tableHeader = regexp.MustCompile(`^\s*\[`)

// SetList rewrites a top-level `key = [...]` line in place so the rest of
// the user's file, comments included, survives.
func SetList(content, key string, values []string) (string, error) {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = strconv.Quote(v)
	}
	line := fmt.Sprintf("%s = [%s]", key, strings.Join(quoted, ", "))

	lines := strings.Split(content, "\n")
	assign := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=`)
	for i, l := range lines {
		if tableHeader.MatchString(l) {
			break
		}
		if assign.MatchString(l) {
			if strings.Count(l, "[") != strings.Count(l, "]") {
				return "", fmt.Errorf("%q spans several lines; edit it by hand", key)
			}
			lines[i] = line
			return strings.Join(lines, "\n"), nil
		}
	}
	if content == "" {
		return line + "\n", nil
	}
	return line + "\n" + content, nil
}

// Set writes `key = value` into [table], replacing an existing assignment or
// adding the key, and the table if need be, while keeping the rest of the file.
func Set(content, table, key, value string) string {
	line := key + " = " + value
	header := regexp.MustCompile(`^\s*\[\s*` + regexp.QuoteMeta(table) + `\s*\]`)
	assign := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=`)
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		if !header.MatchString(l) {
			continue
		}
		for j := i + 1; j < len(lines) && !tableHeader.MatchString(lines[j]); j++ {
			if assign.MatchString(lines[j]) {
				lines[j] = line
				return strings.Join(lines, "\n")
			}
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
