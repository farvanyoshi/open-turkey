This repository was originally forked from [bdcdo/open-turkey](https://github.com/bdcdo/open-turkey). The README below comes directly from that repo. This repo adds some changes to that repo that I added while testing out AI coding tools that I found particularly useful.

# Open Turkey

A command-line productivity blocker for Linux, backed by a `systemd` service.

Open Turkey is an open-source, Linux-native alternative to [Cold Turkey](https://getcoldturkey.com/): it blocks distracting websites and applications and keeps them blocked, even against your own attempts to undo it on impulse. Where Cold Turkey is paid and centered on Windows/macOS, Open Turkey is free, built in Go, and designed around the way Linux actually enforces policy.

It organizes blocking into **blocks** — named groups of:

- **Sites** (domains, e.g. `youtube.com`)
- **Apps** (process names, e.g. `discord`, `telegram-desktop`, or Flatpak app IDs, e.g. `com.discordapp.Discord`)

When you **activate** a block, a daemon continuously ensures the blocking layers stay applied.

## How it works — 4 enforcement layers

Open Turkey doesn't rely on a single, easily-bypassed mechanism. Each active block is enforced on four independent layers, and a `systemd` daemon re-applies them every 5 seconds if anything is tampered with:

1. **`/etc/hosts`** — resolves blocked domains to `0.0.0.0` (affects every program, not just browsers). Written atomically, and every entry is validated so a crafted domain can't inject extra lines.
2. **Firewall (`iptables` + `ip6tables`)** — drops packets to the blocked sites' real IPv4 and IPv6 addresses, and drops DNS-over-HTTPS (DoH) to well-known resolvers so browsers can't resolve names over HTTPS and slip past `/etc/hosts`. The real addresses are looked up directly from public resolvers, bypassing the poisoned `/etc/hosts`.
3. **Browser enterprise policies** — managed `URLBlocklist`/`WebsiteFilter` policies for Firefox, Chromium, Google Chrome, Brave, Edge, Opera and Vivaldi, plus DoH turned off and locked in the browser itself. The user cannot disable these from inside the browser, not even in private/incognito mode.
4. **Process kill** — terminates blocked apps that are running (SIGKILL), matched by exact executable name so unrelated processes aren't caught. A Flatpak app ID matches every process in that app's sandbox, whatever its executables are called. Everything a blocked app has launched is killed with it — e.g. blocking `lutris` (or `steam`, `heroic`) also kills the games started from it. And when an app was opened from your desktop's menu or dock, every process in its desktop app unit is killed too, even ones that were detached from it, as long as the unit's app ID is the blocked name or ends in `.<name>` (so `lutris` covers `net.lutris.Lutris`, and `discord` covers the `com.discordapp.Discord` Flatpak). If you block a shell or session process itself (`bash`, `tmux`, `plasmashell`, …), only that process is killed, not everything started from it.

Because the hosts and firewall layers act below the browser, blocking works even for browsers installed via Snap or Flatpak (where the system-wide browser policy file may not be read).

> **Threat model.** Open Turkey creates *friction*, not a security boundary. Anyone with root can, with enough determination, tear the blocks down — that's intentional: it's your machine, and there is always a recovery path so you can't lock yourself out. The layers, the locked-block rules and the typing challenge exist to outlast an *impulse*, not a deliberate root-level effort. Blocking is IPv4/IPv6 by IP, but IP rules are best-effort: addresses change and CDNs are shared, so `/etc/hosts` and browser policy are the authoritative layers.

## Installation

Prerequisites:

- Linux with `systemd`
- `iptables` available
- Go (to build), at `/usr/local/go/bin` or otherwise on your `PATH`

Recommended:

```bash
sudo ./install.sh
```

This:

- compiles the binary (`CGO_ENABLED=0`, pure-Go SQLite via `modernc.org/sqlite`)
- installs `open-turkey` (a wrapper) and `open-turkey-bin` (the real binary) into `/usr/local/bin`
- adds a rule in `/etc/sudoers.d/open-turkey` so it runs without a password prompt
- installs and starts the `systemd` service `open-turkey.service`
- creates the database at `/var/lib/open-turkey/open-turkey.db`

The installed program is independent of the source directory — once installed, you can remove the project folder and it keeps working.

## Concepts

- **Block**: a set of sites/apps (and optional browser patterns) you block together. A block is either a **blocklist** (block its sites) or an **allowlist** (`--allowlist`: block everything *except* its sites, enforced at the browser layer).
- **Overlapping blocks**: several blocks can be active at once, and everything they enforce is combined: all their blocked sites, apps and patterns apply. Allowlists combine too: with two allowlist blocks active, a site allowed by **either** one is reachable. To make a held block stricter, see [Strengthening a held block](#strengthening-a-held-block).
- **Active**: a block currently in effect (the system is enforcing it).
- **Character lock (`--lock`)**: prevents `stop`. The only way out is `unlock`, which shows a string of random characters and requires typing all of it in one go, with at least 98% accuracy (at most 6 errors in the default 300 characters). Mistakes aren't highlighted (Backspace works, but you have to spot them yourself), paste is rejected, and `--lock-chars` sets the length (default 300 characters, several minutes of typing) — deliberate friction to outlast an impulse. Each character is a letter (upper or lower case) 60% of the time, a digit 35% of the time and a symbol 5% of the time; symbols can be any printable ASCII symbol on a US keyboard (`` !"#$%&'()*+,-./:;<=>?@[\]^_`{|}~ ``).
- **Time lock (`--for` / `--until`)**: the block cannot be removed *at all* — not even with the challenge — until the time passes. The strongest lock.
- **Schedule**: recurring windows (e.g. weekdays 09:00–17:00). The daemon turns the block on when a window opens and off when it closes; while a window is open the block can't be stopped. With **allow windows** it's the other way round: the block is on at all times *except* during its allow windows (e.g. allow games only on Friday and Saturday evenings), and it can never be loosened on the spot — loosening changes are queued for 24 hours, or applied with `--now` after the typing challenge. Starting **2 hours before** a window opens, the block is frozen: it can't be weakened or removed (only made stricter), and that schedule can't be removed, until the window closes.

While a block is *held* (char-locked, time-locked, in a schedule window, or within 2 hours of one opening) it can't be removed or weakened, and `make uninstall` refuses. It can still be made **stricter**: see [Strengthening a held block](#strengthening-a-held-block). Everything is friction, not a security boundary — a determined root user can always recover (see the threat-model note above).

## Commands

### 1) Create and configure a block

```bash
open-turkey block create social-media
open-turkey block add-site social-media instagram.com x.com facebook.com
open-turkey block add-app  social-media discord telegram
```

Blocking an app also kills everything it launched — block `lutris` and the games started from Lutris close too.

For a Flatpak app, block it by its app ID (see `flatpak list --app`). This is more reliable than guessing the process name, since many Flatpaks run under generic names like `python3` or `electron`:

```bash
open-turkey block add-app social-media com.discordapp.Discord
```

Seed from a built-in template (`social-media`, `news`, `video`, `shopping`), or make an allowlist block:

```bash
open-turkey block create focus --template social-media
open-turkey block create work  --allowlist
open-turkey block set-mode work allowlist   # or blocklist
```

Add keyword/wildcard URL patterns (browser layer only):

```bash
open-turkey block add-pattern social-media '*casino*' '*://*/*ads*'
open-turkey block remove-pattern social-media '*casino*'
```

Share a block between machines:

```bash
open-turkey block export social-media > social.json
open-turkey block import social.json
```

Show details:

```bash
open-turkey block info social-media
```

List all blocks:

```bash
open-turkey block list
```

### 2) Activate / deactivate

Activate:

```bash
open-turkey start social-media
```

Activate with a character lock, or a time lock:

```bash
open-turkey start social-media --lock              # typing challenge to remove
open-turkey start social-media --lock --lock-chars 200
open-turkey start social-media --for 2h            # can't be removed for 2 hours
open-turkey start social-media --until 17:00       # can't be removed until 17:00
```

Block something right now without creating a block first:

```bash
open-turkey quick --site reddit.com,x.com --app discord
open-turkey quick --site youtube.com --for 2h      # takes the same lock flags as start
open-turkey stop quick                             # end it (or 'unlock quick' if locked)
```

`quick` uses one reserved block named `quick` (so `block create quick` is refused), which means `status`, `stop`, `unlock` and the locks all work on it as on any block. When `quick` is not active, a new call starts a fresh one-off; when it is active, a call only adds to it and can only strengthen its locks.

Schedule a one-time block:

```bash
open-turkey start social-media --from 22:00 --until 06:00
open-turkey start social-media --from "2027-01-15 09:00" --until "2027-01-15 17:00"
```

Times are local. With clock-only input, the start is the next occurrence of
`--from` and the end is the next occurrence of `--until` after the start.
The daemon enforces the window once and releases it at the end. Manual
activations and recurring schedules can still keep the block active.
The two-hour schedule edit freeze also applies to one-time windows.
Use `status` or `block info <name>` to see upcoming and current windows (numbered).
To cancel an upcoming one-time window, run `open-turkey schedule remove-once social-media 1`;
this is refused once the window is open or starts within two hours.

Skip one occurrence of a recurring block window, decided more than two hours ahead:

```bash
open-turkey schedule skip social-media 1                    # next occurrence of schedule 1
open-turkey schedule skip social-media 1 --date 2027-01-18  # a specific day
```

Undo it with `open-turkey schedule unskip social-media 1 [--date ...]` (never refused).
The schedule stays; only that day's window is cancelled. It is refused once the
occurrence is open or starts within two hours. Allow windows can't be skipped.

Recurring schedule (the daemon activates/deactivates it automatically):

```bash
open-turkey schedule add social-media --days weekdays --from 09:00 --to 17:00
open-turkey schedule add social-media --days sat,sun --from 10:00 --to 12:00
open-turkey schedule list social-media
open-turkey schedule remove social-media 1
```

Allow windows invert this: the block is on at all times **except** while one of its allow windows is open. For example, to allow a `games` block only on Friday and Saturday evenings:

```bash
open-turkey schedule add games --allow --days fri,sat --from 18:00 --to 24:00
```

A block's schedules must be all block windows or all allow windows. `--to 24:00` means midnight, so a window can run to the end of the day without a one-minute gap.

Schedules are numbered `1, 2, 3, …` per block. Removing one moves the later ones down a number (remove `1` from `1, 2, 3` and the old `2`/`3` become `1`/`2`), and a new schedule takes the next number.

Windows are same-day; for an overnight span (e.g. 17:00–05:00) add two windows (`17:00–24:00` and `00:00–05:00`). From **2 hours before** a schedule's window opens until it closes, that schedule **can't be removed** — otherwise deleting it would end the block early or stop it from starting, defeating the point. Schedules whose windows aren't open or about to open can still be removed at any time, and you can always add new block windows.

Whenever its schedule has the block on, or will within 2 hours, the block itself is frozen: it can't be weakened (removing apps or patterns, changing its mode, …) or removed, though it can still be made stricter (see [Strengthening a held block](#strengthening-a-held-block)).

#### Loosening a block with allow windows

A block with allow windows is meant to stay blocked outside them, so it can't be loosened directly **at any time** — not even during an allow window, which would otherwise be the moment to dismantle it. Loosening changes are:

- removing apps or patterns, `remove-site` on a blocklist block, `add-site` on an allowlist block (or `remove-site` that would empty it), and `set-mode`;
- `block remove`;
- adding another allow window, or removing the **last** one (removing one of several only makes the block stricter, so that's immediate).

Such a change is **queued** and applied by the daemon **24 hours** later. Add `--now` to apply it immediately instead, after passing the same typing challenge as `unlock`:

```bash
open-turkey block remove-app games steam          # queued; takes effect in 24h
open-turkey block remove-app games steam --now    # typing challenge, then immediate
open-turkey pending                               # list queued changes
open-turkey pending cancel 1                      # drop one
```

Queued changes also show in `block info` and `status`. If the block is also character- or time-locked (from `start --lock/--for/--until`), loosening is refused, and an already-queued change waits until those locks lift. Changes that make the block stricter (adding apps, sites to a blocklist, patterns, locks) always apply immediately.

Show status:

```bash
open-turkey status
```

Deactivate (only if the block isn't held — see Concepts):

```bash
open-turkey stop social-media
```

Unlock a character-locked block (this also **deactivates** it). Time locks and open schedule windows can't be unlocked — they lift on their own:

```bash
open-turkey unlock social-media
```

To practice or test the challenge without touching any block (no root needed), run this from the source directory, optionally with a length:

```bash
./try-challenge.sh        # 300 characters
./try-challenge.sh 100
```

### 3) Editing a block's lists

Remove a domain from a block:

```bash
open-turkey block remove-site social-media instagram.com
```

Notes:

- If the block is **active**, Open Turkey re-applies the layers so the change takes effect immediately.
- If the block is **held** (character-locked, time-locked, in an open schedule window, or within 2 hours of one opening), you **cannot** loosen it: removing apps or patterns, removing sites from a blocklist, adding sites to an allowlist, and changing its mode are refused. Clear the hold first (unlock, or wait for the time lock / schedule window to end), make your changes, then activate again. Edits that only make it stricter are always allowed (next section).

#### Strengthening a held block

A held block can always be made stricter, since that can't be used to escape it:

| Allowed while held | Why it's safe |
|---|---|
| `block add-app`, `block add-pattern` | apps and patterns are blocked in both modes |
| `block add-site` on a **blocklist** block | blocks more sites |
| `block remove-site` on an **allowlist** block | allows fewer sites — refused if it would leave the block with nothing at all, since an empty block is switched off |
| `start <block> --lock [--lock-chars N]` on an **active** block | adds a char lock, or lengthens the challenge (a shorter `--lock-chars` is refused) |
| `start <block> --for D` / `--until HH:MM` on an **active** block | adds a time lock, or extends it (an earlier end is refused) |

```bash
open-turkey start social-media --for 3h       # already active: extend its time lock
open-turkey block add-site social-media reddit.com
```

If you lock a block that its schedule switched on, the lock outlives the schedule: when the window closes, a time-locked block stays on until its time lock expires (the daemon then switches it off), and a char-locked one stays on until you `unlock` it.

Remove an app (process) from a block:

```bash
open-turkey block remove-app social-media discord
```

Remove an entire block (must be inactive, and not within 2 hours of a schedule window):

```bash
open-turkey block remove social-media
```

## Critical apps and the emergency bypass

Firefox, VS Code and KDE apps (Plasma shell, KWin, Dolphin, Konsole, Kate, ...) can be
blocked, but they keep an escape hatch: `open-turkey bypass firefox|vscode|kde` runs a
100-character typing challenge, then stops killing that group for 30 minutes, even while
a locked, time-locked or scheduled block lists it. The `firefox` bypass also lets
`claude.ai` and `chatgpt.com` through (all layers, applied immediately); every other site
stays blocked. Run it with no
argument to see the groups and any running bypass. The groups are compiled in
(`internal/blocker/critical.go`) and can't be extended from the CLI.

## Service (daemon) and logs

The daemon is managed by `systemd`:

```bash
systemctl status open-turkey
# "systemctl stop/restart" is refused by design; to bounce the daemon use:
sudo systemctl kill open-turkey
journalctl -u open-turkey -f
```

## Uninstall

```bash
sudo make uninstall
```

Uninstalling first runs a guard that **refuses while any block is held** (character-locked, time-locked, in an open schedule window, or within 2 hours of one opening) **or has allow windows**, so uninstalling can't be used to sidestep a lock — clear the hold first, and remove allow windows (queued or `--now`, see above). When it proceeds, it deactivates all blocks and removes every blocking layer (`/etc/hosts` entries, firewall rules, browser policies) so the system is left clean rather than blocked-with-no-tool.

## Intentionally not implemented

Cold Turkey's "Frozen Turkey" locks you out of the whole computer (screen lock / forced logout) for a set time. Open Turkey deliberately does **not** do this: a bug or a mistimed lock could leave you unable to use your own machine with no safe recovery. Time-locked blocks give most of the benefit — un-removable focus for a fixed window — without the lock-out risk. IPv6 is covered by the firewall's IP rules, but those rules are best-effort (shared CDN IPs, changing addresses); `/etc/hosts` and browser policy remain the authoritative layers.

## License

MIT — see [LICENSE](LICENSE).
