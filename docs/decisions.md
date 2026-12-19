# Decisions

## User config file format

Status: accepted (2026-12-19)

### Context and Problem Statement

Users want their own defaults for `lidawake start` and bare `lidawake` (e.g. a shorter deadline or a higher battery cutoff) without retyping flags. Where should those defaults live, and in what format?

### Considered Options

- Flat `key = value` file (Ghostty-style), parsed with the stdlib
- TOML file
- JSON file
- YAML file
- Environment variables (e.g. `LIDAWAKE_MAX`)
- Remembering the last-used settings
- A `lidawake config get/set` subcommand

### Decision Outcome

Chosen: TOML (BurntSushi/toml) at `$XDG_CONFIG_HOME/lidawake/config.toml`, falling back to `~/.config/lidawake/config.toml`, with keys `max` and `min-battery`. Values become the flag defaults, so flags still override them.

- Flat `key = value` was rejected because it is a homemade format with no spec.
- JSON was rejected because it is unpleasant to edit by hand and allows no comments.
- YAML was rejected as too complex for a few keys.
- Environment variables were rejected because they are invisible when debugging and don't reach launchers like Raycast or Shortcuts.
- Remembering the last-used settings was rejected because a one-off `-ignore-lid 24h` would silently become the default, which is dangerous for a tool whose job is to restore sleep.
- A `config` subcommand was rejected as heavy for two keys.

### Consequences

- The CLI reads the file only for `start` and bare `lidawake`. The root daemon never reads it, and `stop`/`status` ignore it, so a broken file can't block `stop`.
- `ignore-lid` is not a config key: as a forgotten default it would break the "reopening the lid restores sleep" promise.
- TOML tables leave room for named presets later without breaking existing files.
- `github.com/BurntSushi/toml` is the project's first dependency.
