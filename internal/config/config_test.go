package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
}

func TestLoadRejectsBadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, content := range []string{"track = [", "[watch]\ninterval = \"10ms\""} {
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
