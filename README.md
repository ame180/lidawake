# lidawake

Keep a MacBook awake with the lid closed — once. Reopening the lid re-enables normal sleep.

## How it works

- Root launchd daemon (`dev.lidawake.daemon`) owns all `pmset` calls.
- CLI talks to it over `/var/run/lidawake.sock` (mode 0600, owned by the installing user, so no `sudo` needed for start/extend/stop/status).
- Session: `start` → `pmset -a disablesleep 1` → poll `AppleClamshellState` every 5 s → lid closed (recorded) → lid opened → `pmset -a disablesleep 0`.
- Safety deadline (duration argument or `-max`, default 12h, cap 72h) ends the session even if the lid never reopens.
- `extend` adds time to the active session's deadline (still capped at 72h from now) and keeps every other setting; running `start` again would reset them to defaults.
- Time-only mode (`-ignore-lid`) skips lid tracking: the session runs until the deadline, battery cutoff, or `stop`.
- Battery cutoff (`-min-battery`, default 20, `0` disables) ends the session when running on battery below that percent. `start` refuses if already below it.
- `stop` with no session still runs `disablesleep 0`, clearing a stray flag (set by hand, or an earlier clear that failed).
- State persisted to `/var/db/lidawake/state.json` on every transition.

Crash / restart behaviour (daemon start):

| Persisted state | Action |
|---|---|
| no active session | `disablesleep 0` (clears stale flag) |
| active, different or unknown boot | end session (`reboot`), `disablesleep 0` |
| active, deadline passed | end session (`deadline`), `disablesleep 0` |
| active, same boot | resume, re-apply `disablesleep 1`, keep "lid was closed" flag |

`KeepAlive` restarts the daemon after a crash. Writes are ordered so a crash between "save state" and "pmset" always recovers safely.

## Install

Requires Go 1.24+.

With `go install`:

```sh
go install github.com/ame180/lidawake@latest
sudo "$(go env GOPATH)/bin/lidawake" install
```

Use the full path: `sudo` won't find `~/go/bin`. If you set `GOBIN`, use that directory instead. To upgrade, run both again.

From a clone:

```sh
make build
sudo ./dist/lidawake install
```

`install` puts binary in `/usr/local/bin/lidawake`, plist in `/Library/LaunchDaemons/`, bootstraps it.

## Use

```sh
lidawake                  # start with defaults, or show status if a session is active
lidawake start            # 12h safety deadline
lidawake start 3h         # same as -max 3h
lidawake start -min-battery 40   # end below 40% on battery; 0 disables
lidawake start -ignore-lid 2h    # stay awake 2h, lid open or closed
lidawake extend 2h        # push the deadline out 2h, keep other settings
lidawake status
lidawake stop             # also fine with no session
```

Flags go before the duration: `start -ignore-lid 2h`, not `start 2h -ignore-lid`.

### Defaults

Set your own defaults for `start` and bare `lidawake` in `~/.config/lidawake/config.toml` (or `$XDG_CONFIG_HOME/lidawake/config.toml`):

```toml
max = "4h"          # quoted; same format as -max
min-battery = 30    # 0 disables the cutoff
```

Flags and the duration argument still override it, and `start -h` shows the effective defaults. When the file supplies a value, `start` names it in its output. An invalid file makes `start` fail; `stop` and `status` never read it.

Log: `/var/log/lidawake.log`.

## Uninstall

```sh
sudo lidawake uninstall   # bootout, remove files, disablesleep 0
```

## Notes

- Daemon clears `disablesleep` on every start when no session is active. A manual `sudo pmset -a disablesleep 1` will be reset at next boot/daemon restart.
- Lid is polled every 5 s. Closing and reopening within one poll goes unnoticed; the session then runs until `stop` or the deadline.
- Closed lid traps heat. On battery, a session ends below the `-min-battery` cutoff (if `pmset -g batt` can't be read, only the deadline applies).
- `uninstall` removes `/usr/local/bin/lidawake` — run it from that path or from the build.
- Installed binary is root-owned, but `/usr/local/bin` may be user-writable (e.g. Intel Homebrew). Moving the daemon binary to a root-only path is planned.

## Development

```sh
make test     # go vet + go test
make lint     # golangci-lint (brew install golangci-lint)
make build    # dist/lidawake, version from git describe
```

## License

MIT, see [LICENSE](LICENSE).
