// control.go — Block control commands: start, stop, unlock, status.
//
// Lifecycle:
//
//	open-turkey start <block>   → Activate a block (start blocking)
//	open-turkey stop <block>    → Deactivate a block (stop blocking)
//	open-turkey unlock <block>  → Unlock a char-locked block via the challenge
//	open-turkey status          → Show the status of every block
//
// WAYS A BLOCK CAN BE "HELD" (not freely removable)
// -------------------------------------------------
//   - Character lock (--lock): removable only by completing the typing
//     challenge via "unlock".
//   - Time lock (--for / --until): cannot be removed AT ALL until the time
//     passes — not even with the challenge. The strongest lock.
//   - Schedule window: while a scheduled window is open, the block is held; the
//     daemon turns it off when the window closes. For edits (not stop/unlock)
//     the hold starts schedule.EditFreeze (2 hours) before the window
//     opens, so a block can't be emptied just before it is due to start.
//
// Locks can be strengthened while held ("start" on an active block adds or
// lengthens a char lock and adds or extends a time lock), never weakened. A
// lock added to a block its schedule activated outlives the schedule: the
// daemon won't deactivate a locked block (see enforce.reconcileSchedules).
//
// All of these are enforced centrally by blockHold so start/stop/unlock/edit and
// uninstall agree on when a block may be removed.
package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/internal/enforce"
	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/brunodcdo/open-turkey/internal/schedule"
	"github.com/spf13/cobra"
)

// ============================================================================
// startCmd — Activate a block
// ============================================================================

var startCmd = &cobra.Command{
	Use:   "start [block]",
	Short: "Activate a block",
	Long: `Activate a block, applying every blocking layer.

Locks (optional, and combinable):
  --lock            Require the typing challenge ('unlock') to deactivate.
  --lock-chars N    Challenge length in characters (default 300, minimum 30).
  --for DURATION    Time lock: cannot be removed for this long (e.g. 2h, 90m, 1h30m).
  --until TIME      Time lock until TIME.
  --from TIME       With --until, schedule a one-time block that lifts automatically.

TIME is a local HH:MM clock time or "YYYY-MM-DD HH:MM". A clock-only time
uses its next occurrence. With --from, a clock-only --until is relative to the start.

A time lock cannot be lifted early by anyone short of root — that is the point.

On a block that is already active, start only strengthens its locks: --lock
adds a char lock (or lengthens it with a larger --lock-chars), and --for or
--until adds a time lock or extends it to a later time. Locks can never be
shortened or removed this way.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		blockName := args[0]

		untilClock, err := cmd.Flags().GetString("until")
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("from") {
			if cmd.Flags().Changed("lock") || cmd.Flags().Changed("lock-chars") || cmd.Flags().Changed("for") {
				return fmt.Errorf("--from uses --until and cannot be combined with --for, --lock or --lock-chars")
			}
			from, _ := cmd.Flags().GetString("from")
			return scheduleOneTime(blockName, from, untilClock, time.Now())
		}

		locks, err := parseLocks(cmd, time.Now())
		if err != nil {
			return err
		}
		useLock, lockChars, lockedUntil := locks.useLock, locks.chars, locks.until

		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		detail, err := database.GetBlock(blockName)
		if err != nil {
			return err
		}
		if len(detail.Sites) == 0 && len(detail.Apps) == 0 && len(detail.Patterns) == 0 {
			return fmt.Errorf("block '%s' has nothing to enforce. Add sites, apps or patterns first", blockName)
		}
		if detail.Active {
			return strengthenLocks(database, detail, useLock, lockChars, locks.charsGiven, lockedUntil)
		}

		chars := 0
		if useLock {
			chars = lockChars
		}
		if err := database.ActivateBlock(blockName, useLock, chars, lockedUntil, false); err != nil {
			return err
		}

		if err := enforce.ApplyFromDB(database); err != nil {
			return fmt.Errorf("failed to apply blocking layers: %w", err)
		}

		msg := fmt.Sprintf("Block '%s' activated successfully", blockName)
		if useLock {
			msg += fmt.Sprintf(" [LOCKED - %d chars]", chars)
		}
		if lockedUntil > 0 {
			msg += fmt.Sprintf(" [TIME-LOCKED until %s]", time.Unix(lockedUntil, 0).Format("2006-01-02 15:04"))
		}
		fmt.Println(msg)
		notify("Open Turkey", fmt.Sprintf("Block '%s' is now active", blockName))
		return nil
	},
}

// lockSpec is the lock requested through the --lock/--lock-chars/--for/--until
// flags shared by start and quick.
type lockSpec struct {
	useLock    bool
	chars      int
	charsGiven bool  // --lock-chars was passed explicitly
	until      int64 // time-lock expiry in unix seconds, 0 = none
}

// addLockFlags registers the lock flags on cmd.
func addLockFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("lock", false, "Lock the block (requires a challenge to deactivate)")
	cmd.Flags().Int("lock-chars", lock.DefaultLockChars, "Number of characters in the unlock challenge")
	cmd.Flags().String("for", "", "Time lock: keep the block un-removable for this duration (e.g. 2h, 90m)")
	cmd.Flags().String("until", "", "End time (HH:MM or YYYY-MM-DD HH:MM)")
}

// parseLocks reads and validates the flags registered by addLockFlags.
func parseLocks(cmd *cobra.Command, now time.Time) (lockSpec, error) {
	var l lockSpec
	var err error
	if l.useLock, err = cmd.Flags().GetBool("lock"); err != nil {
		return l, err
	}
	if l.chars, err = cmd.Flags().GetInt("lock-chars"); err != nil {
		return l, err
	}
	l.charsGiven = cmd.Flags().Changed("lock-chars")
	forDur, err := cmd.Flags().GetString("for")
	if err != nil {
		return l, err
	}
	untilClock, err := cmd.Flags().GetString("until")
	if err != nil {
		return l, err
	}

	if l.useLock && l.chars < lock.MinLockChars {
		return l, fmt.Errorf("--lock-chars must be at least %d (got %d)", lock.MinLockChars, l.chars)
	}
	if cmd.Flags().Changed("for") && cmd.Flags().Changed("until") {
		return l, fmt.Errorf("use only one of --for or --until")
	}

	switch {
	case forDur != "":
		d, err := time.ParseDuration(forDur)
		if err != nil {
			return l, fmt.Errorf("invalid --for duration %q: %w", forDur, err)
		}
		if d <= 0 {
			return l, fmt.Errorf("--for duration must be positive")
		}
		l.until = now.Add(d).Unix()
	case cmd.Flags().Changed("until"):
		t, err := parseBlockTime(now, "until", untilClock)
		if err != nil {
			return l, err
		}
		l.until = t.Unix()
	}
	return l, nil
}

// strengthenLocks handles "start" on a block that is already active: it can add
// or lengthen a char lock and add or extend a time lock, but refuses anything
// that would weaken the current locks. This is safe on a held block, since it
// can only make the hold stronger.
func strengthenLocks(database *db.DB, detail *db.BlockDetail, useLock bool, lockChars int, charsGiven bool, lockedUntil int64) error {
	name := detail.Name
	if !useLock && lockedUntil == 0 {
		return fmt.Errorf("block '%s' is already active (use --lock, --for or --until to strengthen its locks)", name)
	}

	locked, chars, until := detail.Locked, detail.LockChars, detail.LockedUntil
	var changes []string
	if useLock {
		switch {
		case !locked:
			locked, chars = true, lockChars
			changes = append(changes, fmt.Sprintf("LOCKED - %d chars", chars))
		case lockChars > chars && charsGiven:
			chars = lockChars
			changes = append(changes, fmt.Sprintf("challenge lengthened to %d chars", chars))
		case lockChars < chars && charsGiven:
			return fmt.Errorf("block '%s' is already locked with a %d-character challenge; it can't be shortened", name, chars)
		}
	}
	if lockedUntil != 0 {
		if lockedUntil <= until {
			return fmt.Errorf("block '%s' is already time-locked until %s; a time lock can only be extended", name, time.Unix(until, 0).Format("2006-01-02 15:04"))
		}
		until = lockedUntil
		changes = append(changes, fmt.Sprintf("TIME-LOCKED until %s", time.Unix(until, 0).Format("2006-01-02 15:04")))
	}
	if len(changes) == 0 {
		return fmt.Errorf("block '%s' is already active with those locks", name)
	}

	if err := database.StrengthenLocks(name, locked, chars, until); err != nil {
		return err
	}
	fmt.Printf("Block '%s' strengthened: %s\n", name, strings.Join(changes, ", "))
	return nil
}

// ============================================================================
// stopCmd — Deactivate a block
// ============================================================================

var stopCmd = &cobra.Command{
	Use:   "stop [block]",
	Short: "Deactivate a block",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		blockName := args[0]

		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		hold, err := blockHold(database, blockName, time.Now())
		if err != nil {
			return err
		}
		if !hold.active {
			return fmt.Errorf("block '%s' is not active", blockName)
		}
		if hold.scheduledNow {
			return fmt.Errorf("block '%s' is in a scheduled window and can't be stopped until it closes", blockName)
		}
		if hold.timeLocked() {
			return fmt.Errorf("block '%s' is time-locked until %s and can't be stopped before then", blockName, hold.until())
		}
		if hold.charLocked {
			return fmt.Errorf("block '%s' is locked. Use 'open-turkey unlock %s' first", blockName, blockName)
		}

		if err := database.DeactivateBlock(blockName); err != nil {
			return err
		}
		if err := enforce.ApplyFromDB(database); err != nil {
			return err
		}
		fmt.Printf("Block '%s' deactivated successfully\n", blockName)
		notify("Open Turkey", fmt.Sprintf("Block '%s' deactivated", blockName))
		return nil
	},
}

// ============================================================================
// unlockCmd — Unlock a char-locked block via the typing challenge
// ============================================================================

var unlockCmd = &cobra.Command{
	Use:   "unlock [block]",
	Short: "Unlock a locked block via the typing challenge",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		blockName := args[0]

		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		hold, err := blockHold(database, blockName, time.Now())
		if err != nil {
			return err
		}
		if !hold.active {
			return fmt.Errorf("block '%s' is not active", blockName)
		}
		if hold.scheduledNow {
			return fmt.Errorf("block '%s' is in a scheduled window; it will lift automatically when the window closes", blockName)
		}
		if hold.timeLocked() {
			return fmt.Errorf("block '%s' is time-locked until %s; it cannot be unlocked before then", blockName, hold.until())
		}
		if !hold.charLocked {
			return fmt.Errorf("block '%s' is not locked. Use 'open-turkey stop' to deactivate it", blockName)
		}

		success, err := lock.RunChallenge(hold.lockChars)
		if err != nil {
			return fmt.Errorf("failed to run unlock challenge: %w", err)
		}
		if !success {
			fmt.Println("Unlock failed. The block remains active and locked.")
			os.Exit(1)
		}

		if err := database.DeactivateBlock(blockName); err != nil {
			return err
		}
		if err := enforce.ApplyFromDB(database); err != nil {
			return err
		}
		fmt.Printf("Block '%s' unlocked and deactivated successfully\n", blockName)
		return nil
	},
}

// ============================================================================
// statusCmd — Show the status of every block
// ============================================================================

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the status of all blocks",
	RunE: func(cmd *cobra.Command, args []string) error {
		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		blocks, err := database.ListBlocks()
		if err != nil {
			return err
		}
		if len(blocks) == 0 {
			fmt.Println("No blocks registered. Create one with 'open-turkey block create'.")
			return nil
		}

		now := time.Now()
		var active, inactive []string
		for _, block := range blocks {
			detail, err := database.GetBlock(block.Name)
			if err != nil {
				return err
			}
			tags := ""
			if detail.Mode == db.ModeAllowlist {
				tags += " [ALLOWLIST]"
			}
			windows, err := database.OneTimeWindows(detail.Name, now)
			if err != nil {
				return err
			}
			for _, w := range windows {
				tags += fmt.Sprintf(" [ONE-TIME %s]", windowRange(w))
			}
			if detail.Active || len(windows) > 0 && windows[0].Includes(now) {
				if detail.Scheduled {
					tags += " [SCHEDULED]"
				}
				if detail.Locked {
					tags += fmt.Sprintf(" [LOCKED - %d chars]", detail.LockChars)
				}
				if detail.LockedUntil > now.Unix() {
					tags += fmt.Sprintf(" [TIME-LOCKED until %s]", time.Unix(detail.LockedUntil, 0).Format("2006-01-02 15:04"))
				}
				active = append(active, fmt.Sprintf("  %s%s", detail.Name, tags))
			} else {
				inactive = append(inactive, fmt.Sprintf("  %s%s", detail.Name, tags))
			}
		}

		fmt.Println("=== Open Turkey Status ===")
		fmt.Println()
		fmt.Println("Active blocks:")
		printLinesOrNone(active)
		fmt.Println()
		fmt.Println("Inactive blocks:")
		printLinesOrNone(inactive)
		fmt.Println()
		fmt.Printf("Total: %d blocks (%d active, %d inactive)\n", len(active)+len(inactive), len(active), len(inactive))
		if pending, err := database.ListPendingEdits(); err == nil && len(pending) > 0 {
			fmt.Printf("Pending changes: %d (see 'open-turkey pending')\n", len(pending))
		}
		return nil
	},
}

func printLinesOrNone(lines []string) {
	if len(lines) == 0 {
		fmt.Println("  (none)")
		return
	}
	for _, l := range lines {
		fmt.Println(l)
	}
}

// ============================================================================
// Hold state — the single source of truth for "can this block be removed now?"
// ============================================================================

type holdState struct {
	active       bool
	charLocked   bool
	lockChars    int
	lockedUntil  int64
	scheduledNow bool
	// scheduleFrozen: a schedule window is open now or opens within
	// schedule.EditFreeze, whether or not the block is active yet.
	scheduleFrozen bool
	oneTimeFrozen  bool
	now            time.Time
}

func (h holdState) timeLocked() bool { return h.lockedUntil > h.now.Unix() }
func (h holdState) until() string {
	return time.Unix(h.lockedUntil, 0).Format("2006-01-02 15:04")
}

// held reports whether the block currently can't be freely removed/edited.
func (h holdState) held() bool {
	return h.scheduleFrozen || h.active && (h.charLocked || h.timeLocked() || h.scheduledNow)
}

// blockHold gathers everything that determines whether a block may be removed
// or edited right now.
func blockHold(database *db.DB, name string, now time.Time) (holdState, error) {
	detail, err := database.GetBlock(name)
	if err != nil {
		return holdState{}, err
	}
	h := holdState{
		active:      detail.Active,
		charLocked:  detail.Locked,
		lockChars:   detail.LockChars,
		lockedUntil: detail.LockedUntil,
		now:         now,
	}
	windows, err := database.OneTimeWindows(name, now)
	if err != nil {
		return holdState{}, err
	}
	if len(windows) > 0 {
		h.oneTimeFrozen = !windows[0].Start.After(now.Add(schedule.EditFreeze))
		h.scheduledNow = windows[0].Includes(now)
		h.active = h.active || h.scheduledNow
	}
	if detail.Active {
		sched, err := enforce.ScheduleActiveNow(database, name, now)
		if err != nil {
			return holdState{}, err
		}
		h.scheduledNow = h.scheduledNow || sched
	}
	frozen, err := enforce.ScheduleFrozen(database, name, now)
	if err != nil {
		return holdState{}, err
	}
	h.scheduleFrozen = frozen || h.oneTimeFrozen
	return h, nil
}

func init() {
	addLockFlags(startCmd)
	startCmd.Flags().String("from", "", "Schedule a one-time block starting at this time (requires --until)")
	rootCmd.AddCommand(startCmd)
	rootCmd.AddCommand(stopCmd)
	rootCmd.AddCommand(unlockCmd)
	rootCmd.AddCommand(statusCmd)
}
