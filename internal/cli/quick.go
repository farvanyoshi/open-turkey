// quick.go — one-off blocking without creating a named block.
//
//	open-turkey quick --site reddit.com --app discord [--lock] [--for 2h]
//
// "quick" is a thin wrapper over the normal block machinery: everything goes
// into one reserved blocklist block (quickBlock). Because it is an ordinary
// block, locks, stop/unlock, status, the daemon and the hold rules all apply to
// it unchanged ('open-turkey stop quick' ends it).
//
//   - While quick is inactive, each call starts fresh: the previous one-off's
//     entries are discarded, so old sites don't pile up between sessions.
//   - While quick is active, a call only adds to it (and can strengthen its
//     locks). That can only make the block stricter, so it is allowed even when
//     the block is locked, which is also why a held block never gets emptied.
package cli

import (
	"fmt"
	"time"

	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/internal/enforce"
	"github.com/spf13/cobra"
)

// quickBlock is the name of the reserved block that backs 'quick'.
// 'block create' refuses it so a user's own block can't be wiped by a reset.
const quickBlock = "quick"

var quickCmd = &cobra.Command{
	Use:   "quick",
	Short: "Block sites and/or apps right now, without creating a block",
	Long: `Block sites and/or apps immediately, without creating a named block first.

They go into a reserved block called 'quick', so everything that works on a
block works on it: 'status' shows it and 'stop quick' (or 'unlock quick')
ends it. Locks are the same as for 'start'.

  --site DOMAIN     Site to block (repeatable, or comma-separated).
  --app NAME        Process name to block (repeatable, or comma-separated).
  --lock            Require the typing challenge ('unlock') to deactivate.
  --lock-chars N    Challenge length in characters (default 300, minimum 30).
  --for DURATION    Time lock: cannot be removed for this long (e.g. 2h, 90m).
  --until TIME      Time lock until TIME (HH:MM or "YYYY-MM-DD HH:MM").

When 'quick' is not active, each call starts a fresh one-off. When it is
active, the call adds to it, and any lock flags can only strengthen its locks.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		rawSites, err := cmd.Flags().GetStringSlice("site")
		if err != nil {
			return err
		}
		apps, err := cmd.Flags().GetStringSlice("app")
		if err != nil {
			return err
		}
		if len(rawSites) == 0 && len(apps) == 0 {
			return fmt.Errorf("give at least one --site or --app")
		}
		sites, err := normalizeDomains(rawSites)
		if err != nil {
			return err
		}
		locks, err := parseLocks(cmd, time.Now())
		if err != nil {
			return err
		}

		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		active, err := prepareQuickBlock(database)
		if err != nil {
			return err
		}
		// Strengthen the locks first: it validates before anything is changed,
		// so a refused lock leaves the active block untouched.
		if active && (locks.useLock || locks.until != 0) {
			detail, err := database.GetBlock(quickBlock)
			if err != nil {
				return err
			}
			if err := strengthenLocks(database, detail, locks.useLock, locks.chars, locks.charsGiven, locks.until); err != nil {
				return err
			}
		}
		if err := database.AddSites(quickBlock, sites); err != nil {
			return err
		}
		if err := database.AddApps(quickBlock, apps); err != nil {
			return err
		}

		if !active {
			chars := 0
			if locks.useLock {
				chars = locks.chars
			}
			if err := database.ActivateBlock(quickBlock, locks.useLock, chars, locks.until, false); err != nil {
				return err
			}
		}
		if err := enforce.ApplyFromDB(database); err != nil {
			return fmt.Errorf("failed to apply blocking layers: %w", err)
		}

		msg := fmt.Sprintf("Quick block active: %d site(s), %d app(s)", len(sites), len(apps))
		if !active && locks.useLock {
			msg += fmt.Sprintf(" [LOCKED - %d chars]", locks.chars)
		}
		if !active && locks.until > 0 {
			msg += fmt.Sprintf(" [TIME-LOCKED until %s]", time.Unix(locks.until, 0).Format(blockTimeLayout))
		}
		fmt.Println(msg)
		fmt.Print(criticalNote(apps))
		notify("Open Turkey", "Quick block is now active")
		return nil
	},
}

// prepareQuickBlock makes sure the quick block exists and reports whether it is
// active. An inactive one is emptied by recreating it, unless a schedule holds
// it (ensureEditable), so a one-off never inherits the previous one's entries.
func prepareQuickBlock(database *db.DB) (active bool, err error) {
	detail, err := database.GetBlock(quickBlock)
	if err != nil {
		// GetBlock fails when the block doesn't exist yet.
		return false, database.CreateBlock(quickBlock, db.ModeBlocklist)
	}
	if detail.Mode != db.ModeBlocklist {
		return false, fmt.Errorf("block '%s' is reserved for 'quick' and must be a blocklist", quickBlock)
	}
	if detail.Active {
		return true, nil
	}
	if err := ensureEditable(database, quickBlock, false); err != nil {
		return false, err
	}
	if err := database.RemoveBlock(quickBlock); err != nil {
		return false, err
	}
	return false, database.CreateBlock(quickBlock, db.ModeBlocklist)
}

func init() {
	quickCmd.Flags().StringSlice("site", nil, "Site (domain) to block; repeatable or comma-separated")
	quickCmd.Flags().StringSlice("app", nil, "Process name to block; repeatable or comma-separated")
	addLockFlags(quickCmd)
	rootCmd.AddCommand(quickCmd)
}
