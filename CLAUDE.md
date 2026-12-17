# Open Turkey

A command-line (CLI) productivity blocker for Linux, backed by a `systemd` service.

Blocking is organized into **blocks** (named groups) of **sites** (domains) and
**apps** (process names). When a block is activated, a systemd daemon
continuously ensures the blocking layers stay applied.

## Build

```bash
export PATH="/usr/local/go/bin:$PATH"
make build            # CGO_ENABLED=0 go build -o open-turkey ./cmd/open-turkey
sudo ./install.sh     # compiles + installs binary, wrapper, sudoers, systemd and DB
```

Built without CGo because the SQLite driver is `modernc.org/sqlite` (pure Go). To
check that everything compiles: `CGO_ENABLED=0 go build ./...`.

## Architecture

- **Entrypoint** (`cmd/open-turkey/main.go`): lean, just delegates to `cli.Execute()`.
- **CLI** (`internal/cli/`): Cobra commands. `block.go` (block CRUD),
  `control.go` (`start`/`stop`/`unlock`/`status`).
- **Blocking layers** (`internal/blocker/`): `/etc/hosts` (atomic writes),
  iptables + ip6tables firewall (real-IP resolution via a small built-in DNS
  client that bypasses `/etc/hosts`; expanded DoH blocklist), browser policies
  for Firefox/Chrome/Chromium/Brave/Edge/Opera/Vivaldi (blocklist, allowlist,
  wildcard patterns, DoH disabled), and exact-name process killing (plus Flatpak app IDs, matched via the
  `app-flatpak-<ID>-<n>.scope` cgroup or `/.flatpak-info`, and desktop app units
  `app-[<launcher>-]<ID>-<n>.scope`/`@….service` whose ID is or ends in `.<name>`); every
  descendant of a matched process is killed too, except under shells/session processes. Domain
  validation (`validate.go`) guards against `/etc/hosts` injection.
- **Enforce** (`internal/enforce/`): turns the active blocks into layer inputs
  (everything, allowlists included, unioned across active blocks); `Apply`
  (CLI, on state change) and `Tick` (daemon, per cycle: due queued edits +
  schedule reconciliation + drift-only reapply). Single source of truth so CLI
  and daemon agree.
- **Quick** (`cli/quick.go`): `quick --site/--app [lock flags]` one-off blocking via a reserved
  blocklist block `quick` (`block create` refuses the name), reusing start's lock flags
  (`addLockFlags`/`parseLocks`) and every hold/stop/unlock rule. Inactive → recreated empty
  per call; active → additions only, locks only strengthened.
- **Schedule** (`internal/schedule/`): pure time logic for recurring windows
  (block windows, or `--allow` windows that keep a block on except while open);
  `EditFreeze` (2 h) is the lead time before a window during which the CLI
  refuses weakening edits/removals of that block or schedule. `schedule skip` cancels one occurrence
  of a recurring block window (`schedule_skips`, `schedule.Skip`) if it starts > `EditFreeze` away (`schedule unskip` undoes it);
  `schedule remove-once` cancels an upcoming one-time window under the same rule.
- **Holds** (`internal/cli/`): `blockHold` decides whether a block is held;
  `ensureEditable` refuses only edits that would weaken a held block, and
  `start` on an active block can only strengthen its locks. A block with allow
  windows is never loosened directly: `gateEdit` (`loosen.go`) queues the edit
  for `LoosenDelay` (24h, applied by the daemon) or, with `--now`, runs the
  typing challenge first.
- **Daemon** (`internal/daemon/`): systemd service, calls `enforce.Tick` every 5s.
- **Guard** (`internal/guard/`): anti-tamper for `sudo systemctl`. Unit files live in Go (no
  `systemd/` dir); `open-turkey-bin guard` writes/repairs them. The service has
  `RefuseManualStop` + unlimited restarts; a 15s watchdog timer and the daemon (every 30s) each
  re-create/unmask/enable/start the other. Uninstall deletes the units *before* stopping them.
- **Critical apps** (`blocker/critical.go`, `cli/bypass.go`, `db/bypass.go`): Firefox, VS Code and
  KDE are hardcoded groups (deliberately not extensible via CLI/DB/config). They can be blocked, but
  `bypass <group>` (typing challenge, 100 chars) pauses killing that group for 30 min, even under
  char/time locks or schedule windows; `enforce.skipBypassedApps` filters the kill list. The firefox
  bypass also frees `claude.ai` and `chatgpt.com` (`blocker.BypassSites`; subdomains too) from the hosts,
  firewall and browser-policy layers via `enforce.skipBypassedSites`; all other sites stay blocked.
- **DB** (`internal/db/`): SQLite at `/var/lib/open-turkey/open-turkey.db` (WAL);
  `OPEN_TURKEY_DB` overrides the path (tests only; the unit never sets it).
  `db.go` core + `features.go` (modes, patterns, schedules, time locks, schema
  upgrades) + `pending.go` (queued loosening edits).
- **Lock** (`internal/lock/`): raw-mode, paste-resistant typing challenge (random
  characters: 60% letters, 35% digits, 5% symbols) that gates a char-locked
  block's deactivation.

## System installation

`make install` copies everything outside the source directory: the real binary to
`/usr/local/bin/open-turkey-bin`, the `open-turkey` wrapper (does `exec sudo`), a rule
in `/etc/sudoers.d/open-turkey`, the `open-turkey.service` unit and the DB in
`/var/lib/open-turkey/`. The installed program doesn't depend on the project folder.

## Commands

Full usage and examples in `README.md`. Summary:
`block create [--allowlist] [--template T] | add-site | add-app | remove-site |
remove-app | add-pattern | remove-pattern | set-mode | export | import | list |
info | remove`, `start [--lock] [--lock-chars N] [--for D | --until HH:MM]`,
`quick --site/--app`, `stop`, `unlock`, `bypass [group]`, `status`, `schedule add [--allow]|list|remove`,
`pending [cancel N]` (loosening edits take `--now`), and the hidden
`prepare-uninstall` (run by `make uninstall`).

`./try-challenge.sh [length]` (source: `cmd/try-challenge/`) builds and runs the
unlock challenge on its own for practice/testing; it touches no blocks.
