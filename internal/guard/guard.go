// Package guard keeps Open Turkey's systemd units alive.
//
// Root can always stop a service, so the goal is not to be unstoppable but to
// make "sudo systemctl stop open-turkey" a poor escape hatch:
//
//   - the service refuses manual stop/restart (RefuseManualStop) and restarts
//     itself without limit after being killed;
//   - a timer runs "open-turkey-bin guard" every 15 s, which repairs the
//     units (restores deleted/edited unit files, removes drop-ins, unmasks,
//     re-enables) and starts whatever is not running;
//   - the daemon runs the same repair itself, so stopping or masking the
//     timer is undone too. Each side watches the other.
//
// A determined root user can still beat this (kill both and edit quickly, or
// rename the binary), but it takes real effort and knowledge of how it works.
package guard

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	unitDir = "/etc/systemd/system"
	binary  = "/usr/local/bin/open-turkey-bin"

	ServiceUnit      = "open-turkey.service"
	GuardServiceUnit = "open-turkey-guard.service"
	GuardTimerUnit   = "open-turkey-guard.timer"
)

const serviceText = `[Unit]
Description=Open Turkey - Productivity Blocker
Documentation=https://github.com/brunodcdo/open-turkey
After=network.target
# "systemctl stop/restart" is refused; use "systemctl kill" or uninstall.
RefuseManualStop=yes
# Never give up restarting, however often the process is killed.
StartLimitIntervalSec=0

[Service]
Type=simple
ExecStart=` + binary + ` daemon
Restart=always
RestartSec=2
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
`

const guardServiceText = `[Unit]
Description=Open Turkey - unit watchdog
StartLimitIntervalSec=0

[Service]
Type=oneshot
ExecStart=` + binary + ` guard
`

const guardTimerText = `[Unit]
Description=Open Turkey - unit watchdog timer
RefuseManualStop=yes

[Timer]
OnBootSec=20s
OnUnitInactiveSec=15s
AccuracySec=1s

[Install]
WantedBy=timers.target
`

type unit struct{ name, text string }

var units = []unit{
	{ServiceUnit, serviceText},
	{GuardServiceUnit, guardServiceText},
	{GuardTimerUnit, guardTimerText},
}

// UnitNames lists every unit file the guard manages.
func UnitNames() []string {
	var n []string
	for _, u := range units {
		n = append(n, u.name)
	}
	return n
}

func systemctl(args ...string) (string, error) {
	out, err := exec.Command("systemctl", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Ensure repairs the unit files, enablement and running state. It is
// idempotent and cheap when nothing is wrong. It returns the first error but
// still tries every step.
func Ensure() error {
	var first error
	note := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}

	reload := false
	for _, u := range units {
		changed, err := writeUnit(u)
		note(err)
		reload = reload || changed
	}
	// A drop-in directory could override ExecStart or other settings.
	for _, u := range units {
		dropIn := filepath.Join(unitDir, u.name+".d")
		if _, err := os.Lstat(dropIn); err == nil {
			note(os.RemoveAll(dropIn))
			reload = true
		}
	}
	if reload {
		_, err := systemctl("daemon-reload")
		note(err)
	}

	for _, name := range []string{GuardTimerUnit, ServiceUnit} {
		if state, _ := systemctl("is-enabled", name); state != "enabled" {
			_, err := systemctl("enable", name)
			note(err)
		}
		if state, _ := systemctl("is-active", name); state != "active" {
			_, err := systemctl("start", name)
			note(err)
		}
	}
	return first
}

// writeUnit installs one unit file if it is missing or different, replacing a
// mask symlink (-> /dev/null) rather than writing through it.
func writeUnit(u unit) (bool, error) {
	path := filepath.Join(unitDir, u.name)
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(path); err != nil {
				return false, err
			}
		} else if cur, err := os.ReadFile(path); err == nil && bytes.Equal(cur, []byte(u.text)) {
			return false, nil
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(u.text), 0o644); err != nil {
		return false, fmt.Errorf("write %s: %w", u.name, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return false, err
	}
	return true, nil
}
