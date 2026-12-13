package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
)

func TestLoadDefaultsWhenMissing(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Tracks("anything") || cfg.Watch.Grace != 15*time.Second {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
}

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := `
track = ["dev", "schema", "work-*"]
ignore = ["work-tmp"]

[watch]
grace = "30s"

[restore]
run = ["htop", "npm run *"]
scrollback = 2000
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"dev": true, "work-api": true, "work-tmp": false, "scratch": false} {
		if got := cfg.Tracks(name); got != want {
			t.Errorf("Tracks(%q) = %v", name, got)
		}
	}
	if cfg.Watch.Grace != 30*time.Second || cfg.Watch.Interval != 2*time.Second {
		t.Errorf("watch = %+v", cfg.Watch)
	}
	if !cfg.Runs("npm run dev") || cfg.Runs("npm install") {
		t.Error("restore.run matching is wrong")
	}
	if cfg.Restore.Scrollback != 2000 || Default().Restore.Scrollback != 0 {
		t.Errorf("scrollback = %d", cfg.Restore.Scrollback)
	}
}

func TestLoadRejectsBadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, content := range []string{"track = [", "[watch]\ninterval = \"10ms\"", "[restore]\nscrollback = -1"} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("expected error for %q", content)
		}
	}
}

func TestMatch(t *testing.T) {
	cases := []struct {
		pattern, s string
		want       bool
	}{
		{"*", "x", true},
		{"dev", "dev", true},
		{"dev", "dev2", false},
		{"ssh *", "ssh prod.example.com", true},
		{"a.b", "axb", false},
		{"v?", "v1", true},
	}
	for _, tc := range cases {
		if got := Match(tc.pattern, tc.s); got != tc.want {
			t.Errorf("Match(%q, %q) = %v", tc.pattern, tc.s, got)
		}
	}
}

func TestSetList(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"empty file", "", "track = [\"dev\"]\n"},
		{"replace in place", "# mine\ntrack = [\"*\"]\n\n[watch]\ngrace = \"5s\"\n", "# mine\ntrack = [\"dev\"]\n\n[watch]\ngrace = \"5s\"\n"},
		{"prepend when missing", "[watch]\ntrack = 1\n", "track = [\"dev\"]\n[watch]\ntrack = 1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SetList(tc.in, "track", []string{"dev"})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	if _, err := SetList("track = [\n  \"a\",\n]\n", "track", nil); err == nil {
		t.Error("expected error for multi-line array")
	}
}

func TestSet(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"empty file", "", "[restore]\non_start = true\n"},
		{"no table", "track = [\"dev\"]\n", "track = [\"dev\"]\n\n[restore]\non_start = true\n"},
		{"table without key", "[restore]\nrun = [\"htop\"]\n", "[restore]\non_start = true\nrun = [\"htop\"]\n"},
		{"existing key", "[restore]\non_start = false # later\n\n[watch]\ngrace = \"5s\"\n", "[restore]\non_start = true\n\n[watch]\ngrace = \"5s\"\n"},
		{"key in another table", "[watch]\non_start = 1\n", "[watch]\non_start = 1\n\n[restore]\non_start = true\n"},
	}
	for _, tc := range cases {
		got := Set(tc.in, "restore", "on_start", "true")
		if got != tc.want {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.name, got, tc.want)
		}
		var cfg Config
		if _, err := toml.Decode(got, &cfg); err != nil || !cfg.Restore.OnStart {
			t.Errorf("%s: result doesn't parse as intended: %v", tc.name, err)
		}
	}
}

func TestTemplateLoadsAsTheDefaults(t *testing.T) {
	cfg := Default()
	if _, err := toml.Decode(Template, &cfg); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Errorf("template gives %+v, want the defaults", cfg)
	}
}

func TestSettingsReplaceTheTemplateExamples(t *testing.T) {
	got := Set(Template, "restore", "on_start", "true")
	got = Set(got, "picker", "key", `"T"`)
	got, err := SetList(got, "track", []string{"dev"})
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"# on_start = false", `# key = "R"`, `# track = ["*"]`} {
		if strings.Contains(got, gone) {
			t.Errorf("example %q left beside its setting:\n%s", gone, got)
		}
	}
	for _, kept := range []string{"# Bring saved sessions back whenever tmux starts.", "# scrollback = 0", "# ignore = []"} {
		if !strings.Contains(got, kept) {
			t.Errorf("lost %q:\n%s", kept, got)
		}
	}
	cfg := Default()
	if _, err := toml.Decode(got, &cfg); err != nil {
		t.Fatal(err)
	}
	if !cfg.Restore.OnStart || cfg.Picker.Key != "T" || !reflect.DeepEqual(cfg.Track, []string{"dev"}) {
		t.Errorf("settings read back as %+v", cfg)
	}
}
