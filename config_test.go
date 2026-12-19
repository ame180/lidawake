package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "lidawake", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadUserConfigMissingFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := loadUserConfig()
	if err != nil || cfg.Max != nil || cfg.MinBattery != nil {
		t.Fatalf("loadUserConfig() = %+v, %v; want empty config", cfg, err)
	}
	want := startOptions{maxDuration: defaultMax, minBattery: defaultMinBattery}
	if got := cfg.startDefaults(); got != want {
		t.Errorf("startDefaults() = %+v, want built-ins %+v", got, want)
	}
}

func TestLoadUserConfig(t *testing.T) {
	writeConfig(t, "# my defaults\nmax = \"4h\"\nmin-battery = 30\n")
	cfg, err := loadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	want := startOptions{maxDuration: 4 * time.Hour, minBattery: 30}
	if got := cfg.startDefaults(); got != want {
		t.Errorf("startDefaults() = %+v, want %+v", got, want)
	}
}

func TestLoadUserConfigErrors(t *testing.T) {
	cases := []struct {
		content string
		mention string
	}{
		{"max = 4h\n", "line 1"},
		{"max = \"4x\"\n", "max"},
		{"max = \"73h\"\n", "max must be between 1s and 72h"},
		{"max = 4\n", "max must be between"},
		{"min-battery = 100\n", "min-battery must be between 0 and 99"},
		{"min-battery = \"30\"\n", "min-battery"},
		{"ignore-lid = true\n", `unknown key ignore-lid`},
	}
	for _, c := range cases {
		path := writeConfig(t, c.content)
		_, err := loadUserConfig()
		if err == nil || !strings.Contains(err.Error(), c.mention) || !strings.Contains(err.Error(), path) {
			t.Errorf("config %q: error = %v, want one naming the file and mentioning %s", c.content, err, c.mention)
		}
	}
}

func TestParseStartArgsWithConfig(t *testing.T) {
	configMax, battery := 4*time.Hour, 30
	cfg := userConfig{Path: "/cfg.toml", Max: &configMax, MinBattery: &battery}
	cases := []struct {
		args []string
		want startOptions
	}{
		{nil, startOptions{maxDuration: configMax, minBattery: battery, defaultsFrom: "/cfg.toml"}},
		{[]string{"2h"}, startOptions{maxDuration: 2 * time.Hour, minBattery: battery, defaultsFrom: "/cfg.toml"}},
		{[]string{"-min-battery", "0"}, startOptions{maxDuration: configMax, minBattery: 0, defaultsFrom: "/cfg.toml"}},
		{[]string{"-min-battery", "0", "2h"}, startOptions{maxDuration: 2 * time.Hour, minBattery: 0}},
		{[]string{"-max", "1h", "-min-battery", "50"}, startOptions{maxDuration: time.Hour, minBattery: 50}},
	}
	for _, c := range cases {
		got, err := parseStartArgs(c.args, cfg)
		if err != nil || got != c.want {
			t.Errorf("parseStartArgs(%q) = %+v, %v; want %+v", c.args, got, err, c.want)
		}
	}
}
