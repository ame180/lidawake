package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/ame180/lidawake/internal/daemon"
)

// A nil field was not set in the file.
type userConfig struct {
	Path       string         `toml:"-"`
	Max        *time.Duration `toml:"max"`
	MinBattery *int           `toml:"min-battery"`
}

func configPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "lidawake", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "lidawake", "config.toml"), nil
}

// A missing file is an empty config. Only start reads it, so a broken file
// never blocks stop or status.
func loadUserConfig() (userConfig, error) {
	path, err := configPath()
	if err != nil {
		return userConfig{}, err
	}
	cfg := userConfig{Path: path}
	md, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, fs.ErrNotExist) {
		return userConfig{Path: path}, nil
	}
	if err != nil {
		return userConfig{}, fmt.Errorf("%s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, key := range undecoded {
			keys[i] = key.String()
		}
		return userConfig{}, fmt.Errorf("%s: unknown key %s (known: max, min-battery)", path, strings.Join(keys, ", "))
	}
	if cfg.Max != nil && (*cfg.Max < time.Second || *cfg.Max > maxAllowed) {
		return userConfig{}, fmt.Errorf("%s: max must be between 1s and %s, e.g. max = \"4h\"", path, formatDuration(maxAllowed))
	}
	if cfg.MinBattery != nil && (*cfg.MinBattery < 0 || *cfg.MinBattery > daemon.MaxMinBattery) {
		return userConfig{}, fmt.Errorf("%s: min-battery must be between 0 and %d", path, daemon.MaxMinBattery)
	}
	return cfg, nil
}

func (cfg userConfig) startDefaults() startOptions {
	opts := startOptions{maxDuration: defaultMax, minBattery: defaultMinBattery}
	if cfg.Max != nil {
		opts.maxDuration = *cfg.Max
	}
	if cfg.MinBattery != nil {
		opts.minBattery = *cfg.MinBattery
	}
	return opts
}
