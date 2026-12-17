// schedule.go — recurring block schedules.
//
//	open-turkey schedule add <block> --days weekdays --from 09:00 --to 17:00
//	open-turkey schedule add <block> --allow --days fri,sat --from 18:00 --to 24:00
//	open-turkey schedule list <block>
//	open-turkey schedule remove <block> <number>
//	open-turkey schedule skip <block> <number> [--date YYYY-MM-DD]
//	open-turkey schedule unskip <block> <number> [--date YYYY-MM-DD]
//
// A block's schedules are either block windows (the block is on while one is
// open) or allow windows (the block is on at all times except while one is
// open); a block can't mix the two. While its schedule enforces it, the daemon
// keeps the block active and the CLI refuses to stop/unlock it (see blockHold).
//
// Schedule changes that would leave the block off when it would otherwise be on
// (removing a block window, adding an allow window, removing the last allow
// window) are refused if that would take effect now or within
// schedule.EditFreeze, so they can't be used to end the block early or stop it
// from starting. Windows are same-day (the end may be 24:00); express an
// overnight span as two windows.
//
// Schedules are numbered 1..n per block; removing one renumbers the later
// ones down, and a new schedule takes the next (lowest free) number.
package cli

import (
	"fmt"
	"strconv"
	"time"

	"github.com/brunodcdo/open-turkey/internal/db"
	"github.com/brunodcdo/open-turkey/internal/schedule"
	"github.com/spf13/cobra"
)

var scheduleCmd = &cobra.Command{
	Use:   "schedule",
	Short: "Manage recurring block schedules",
}

var scheduleAddCmd = &cobra.Command{
	Use:   "add [block]",
	Short: "Add a recurring block window (or, with --allow, an allow window) to a block",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		daysSpec, _ := cmd.Flags().GetString("days")
		fromSpec, _ := cmd.Flags().GetString("from")
		toSpec, _ := cmd.Flags().GetString("to")
		allow, _ := cmd.Flags().GetBool("allow")

		if fromSpec == "" || toSpec == "" {
			return fmt.Errorf("--from and --to are required (HH:MM)")
		}
		days, err := schedule.ParseDays(daysSpec)
		if err != nil {
			return err
		}
		start, err := schedule.ParseTimeOfDay(fromSpec)
		if err != nil {
			return err
		}
		end, err := schedule.ParseEndTime(toSpec)
		if err != nil {
			return err
		}
		if start >= end {
			return fmt.Errorf("--from (%s) must be before --to (%s); for an overnight window add two schedules", fromSpec, toSpec)
		}
		w := schedule.Window{Days: days, Start: start, End: end, Allow: allow}

		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		// ListSchedules also confirms the block exists.
		schedules, err := database.ListSchedules(name)
		if err != nil {
			return err
		}
		// An allow window opens a gap in the block. On a block that already
		// has allow windows that is a loosening edit (queued, or --now with
		// the typing challenge). Otherwise it can't be added if the gap would
		// start now or within schedule.EditFreeze.
		if allow && len(schedules) > 0 && schedules[0].Allow {
			proceed, err := gateEdit(cmd, database, name, false, db.Edit{Action: db.EditAddSchedule, Window: w})
			if err != nil || !proceed {
				return err
			}
		} else {
			from := db.Windows(schedules)
			if schedule.Weakens(from, append(from, w), time.Now(), schedule.EditFreeze) {
				return fmt.Errorf("that allow window would lift '%s' now or within %s; add it at least %s before it opens", name, freezeLead(), freezeLead())
			}
		}

		if err := database.AddSchedule(name, w); err != nil {
			return err
		}
		fmt.Printf("Schedule %d added to '%s': %s\n", len(schedules)+1, name, w)
		if allow && len(schedules) == 0 {
			fmt.Printf("'%s' will now be on at all times except during its allow windows.\n", name)
		}
		return nil
	},
}

var scheduleListCmd = &cobra.Command{
	Use:   "list [block]",
	Short: "List a block's schedules",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		schedules, err := database.ListSchedules(name)
		if err != nil {
			return err
		}
		if len(schedules) == 0 {
			fmt.Printf("Block '%s' has no schedules.\n", name)
			return nil
		}
		fmt.Printf("Schedules for '%s':\n", name)
		for _, s := range schedules {
			fmt.Printf("  [%d] %s\n", s.Num, s.Window())
		}
		printSkips(database, name)
		return nil
	},
}

var scheduleRemoveCmd = &cobra.Command{
	Use:   "remove [block] [number]",
	Short: "Remove a schedule from a block by its number (later ones are renumbered)",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]
		num, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("invalid schedule number %q", args[1])
		}
		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		// Don't let removing a schedule become a way around it: removing the
		// block window that is holding the block (or is about to), or the
		// last allow window while the block is on, would make the daemon
		// deactivate it, or never activate it. So a removal that would lift
		// the block now or within schedule.EditFreeze is refused; others are
		// fine (removing one of several allow windows only strengthens it).
		schedules, err := database.ListSchedules(name)
		if err != nil {
			return err
		}
		if num < 1 || num > len(schedules) {
			return fmt.Errorf("schedule %d not found in block '%s'", num, name)
		}
		from := db.Windows(schedules)
		to := append(append([]schedule.Window{}, from[:num-1]...), from[num:]...)
		switch {
		case from[num-1].Allow && len(schedules) == 1:
			// Removing the last allow window leaves the block unscheduled:
			// a loosening edit (queued, or --now with the typing challenge).
			proceed, err := gateEdit(cmd, database, name, false, db.Edit{Action: db.EditRemoveSchedule, Window: from[num-1]})
			if err != nil || !proceed {
				return err
			}
		case from[num-1].Allow:
			// Removing one of several allow windows only makes it stricter.
		case schedule.Weakens(from, to, time.Now(), schedule.EditFreeze):
			return fmt.Errorf("schedule %d for '%s' is in its window or starts within %s, and can't be removed until the window closes", num, name, freezeLead())
		}

		if err := database.RemoveSchedule(name, num); err != nil {
			return err
		}
		fmt.Printf("Schedule %d removed from '%s'.\n", num, name)
		return nil
	},
}

var scheduleSkipCmd = &cobra.Command{
	Use:   "skip [block] [number]",
	Short: "Skip one upcoming occurrence of a recurring block window (decided over the edit freeze ahead)",
	Long: `Cancels a single occurrence of a recurring block window; the schedule itself
stays. Without --date it skips the next occurrence. An occurrence that is open
or starts within the edit freeze (2 hours) can't be skipped.`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		num, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("invalid schedule number %q", args[1])
		}
		date, _ := cmd.Flags().GetString("date")
		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()
		return skipOccurrence(database, args[0], num, date, time.Now())
	},
}

func skipOccurrence(database *db.DB, name string, num int, date string, now time.Time) error {
	s, err := database.GetSchedule(name, num)
	if err != nil {
		return err
	}
	w := s.Window()
	if w.Allow {
		return fmt.Errorf("schedule %d of '%s' is an allow window; only block windows can be skipped", num, name)
	}
	var start time.Time
	if date == "" {
		var ok bool
		if date, start, ok = w.NextOccurrence(now); !ok {
			return fmt.Errorf("schedule %d of '%s' has no upcoming occurrence", num, name)
		}
	} else {
		day, err := time.ParseInLocation(schedule.DateLayout, date, now.Location())
		if err != nil || day.Format(schedule.DateLayout) != date {
			return fmt.Errorf("invalid --date %q (want YYYY-MM-DD)", date)
		}
		var ok bool
		if start, ok = w.OccurrenceStart(day); !ok {
			return fmt.Errorf("schedule %d of '%s' (%s) doesn't run on %s", num, name, w, date)
		}
	}
	if !start.After(now.Add(schedule.EditFreeze)) {
		return fmt.Errorf("the %s occurrence of schedule %d for '%s' is open or starts within %s, and can't be skipped (pass --date to skip a later one)", date, num, name, freezeLead())
	}
	if err := database.AddScheduleSkip(name, schedule.Skip{Date: date, Window: w}, now); err != nil {
		return err
	}
	fmt.Printf("Skipping schedule %d (%s) of '%s' on %s.\n", num, w, name, date)
	return nil
}

var scheduleUnskipCmd = &cobra.Command{
	Use:   "unskip [block] [number]",
	Short: "Restore a skipped occurrence of a recurring block window",
	Long: `Undoes 'schedule skip'. Without --date it restores the soonest skipped
occurrence of that schedule. This only strengthens the block, so it is never refused.`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		num, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("invalid schedule number %q", args[1])
		}
		date, _ := cmd.Flags().GetString("date")
		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()
		return unskipOccurrence(database, args[0], num, date)
	},
}

func unskipOccurrence(database *db.DB, name string, num int, date string) error {
	s, err := database.GetSchedule(name, num)
	if err != nil {
		return err
	}
	w := s.Window()
	if date == "" {
		skips, err := database.ScheduleSkips(name)
		if err != nil {
			return err
		}
		for _, k := range skips { // soonest first
			if k.Window == w {
				date = k.Date
				break
			}
		}
		if date == "" {
			return fmt.Errorf("schedule %d of '%s' has no skipped occurrences", num, name)
		}
	}
	removed, err := database.RemoveScheduleSkip(name, schedule.Skip{Date: date, Window: w})
	if err != nil {
		return err
	}
	if !removed {
		return fmt.Errorf("schedule %d of '%s' isn't skipped on %s", num, name, date)
	}
	fmt.Printf("Schedule %d (%s) of '%s' will run on %s again.\n", num, w, name, date)
	return nil
}

func init() {
	scheduleUnskipCmd.Flags().String("date", "", "Skipped occurrence to restore, YYYY-MM-DD (default: the soonest)")
	scheduleCmd.AddCommand(scheduleUnskipCmd)

	scheduleSkipCmd.Flags().String("date", "", "Occurrence to skip, YYYY-MM-DD (default: the next one)")
	scheduleCmd.AddCommand(scheduleSkipCmd)

	scheduleAddCmd.Flags().String("days", "daily", "Days: daily, weekdays, weekends, mon-fri, or mon,wed,fri")
	scheduleAddCmd.Flags().String("from", "", "Start time HH:MM (required)")
	scheduleAddCmd.Flags().String("to", "", "End time HH:MM, or 24:00 for midnight (required)")
	scheduleAddCmd.Flags().Bool("allow", false, "Allow window: keep the block on at all times except during its allow windows")

	addNowFlag(scheduleAddCmd, scheduleRemoveCmd)

	scheduleCmd.AddCommand(scheduleAddCmd)
	scheduleCmd.AddCommand(scheduleListCmd)
	scheduleCmd.AddCommand(scheduleRemoveCmd)
	rootCmd.AddCommand(scheduleCmd)
}

// printSkips lists a block's skipped occurrences, if any.
func printSkips(database *db.DB, name string) {
	skips, err := database.ScheduleSkips(name)
	if err != nil || len(skips) == 0 {
		return
	}
	fmt.Println("Skipped:")
	for _, k := range skips {
		fmt.Printf("  %s %s\n", k.Date, k.Window)
	}
}
