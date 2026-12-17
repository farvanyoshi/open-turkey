// Package schedule holds the pure time logic for recurring block windows,
// shared by the CLI (parsing/formatting user input) and the daemon (deciding
// whether a window is active right now).
//
// A window is a set of weekdays plus a start and end time-of-day. Windows are
// same-day only (start must be before end; the end may be 24:00); an overnight
// span like 22:00–06:00 is expressed as two windows. Keeping it same-day avoids
// ambiguous "which day does the mask refer to" logic and keeps the daemon's
// decision trivial to reason about.
//
// A window is either a block window (the block is on while it is open) or an
// allow window (the block is on at all times except while one is open). See
// Enforced.
package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Day bits. These match time.Weekday (Sunday = 0) shifted into a bitmask.
const (
	Sunday    = 1 << time.Sunday
	Monday    = 1 << time.Monday
	Tuesday   = 1 << time.Tuesday
	Wednesday = 1 << time.Wednesday
	Thursday  = 1 << time.Thursday
	Friday    = 1 << time.Friday
	Saturday  = 1 << time.Saturday

	Weekdays = Monday | Tuesday | Wednesday | Thursday | Friday
	Weekend  = Saturday | Sunday
	AllDays  = Weekdays | Weekend
)

// Window is a recurring window: the days it applies and the minute-of-day
// range [Start, End) it covers.
type Window struct {
	Days  int  // bitmask of day constants
	Start int  // minutes since midnight, inclusive
	End   int  // minutes since midnight, exclusive (up to 1440, i.e. 24:00)
	Allow bool // allow window (a gap in an always-on block) instead of a block window
}

// String renders the window as shown to users, e.g. "weekdays 09:00-17:00" or
// "allow fri,sat 18:00-24:00".
func (w Window) String() string {
	s := fmt.Sprintf("%s %s-%s", FormatDays(w.Days), FormatMinutes(w.Start), FormatMinutes(w.End))
	if w.Allow {
		s = "allow " + s
	}
	return s
}

// ActiveAt reports whether the window covers the instant t.
func (w Window) ActiveAt(t time.Time) bool {
	if w.Days&(1<<uint(t.Weekday())) == 0 {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	return m >= w.Start && m < w.End
}

// Enforced reports whether a block with the windows ws should be on at t: when
// any block window is open, or when it has allow windows and none of them is
// open. A block with no windows is never enforced by its schedule.
func Enforced(ws []Window, t time.Time) bool {
	return EnforcedSkipping(ws, nil, t)
}

// DateLayout is how a Skip's date is written.
const DateLayout = "2006-01-02"

// Skip cancels one occurrence of a block window: the window w on the given
// local date (DateLayout) is treated as closed. Allow windows are never
// skipped, since skipping one would only make the block stricter.
type Skip struct {
	Date   string
	Window Window
}

// EnforcedSkipping is Enforced with the occurrences in skips cancelled.
func EnforcedSkipping(ws []Window, skips []Skip, t time.Time) bool {
	hasAllow, inAllow := false, false
	for _, w := range ws {
		if !w.Allow {
			if w.ActiveAt(t) && !skipped(skips, w, t) {
				return true
			}
			continue
		}
		hasAllow = true
		if w.ActiveAt(t) {
			inAllow = true
		}
	}
	return hasAllow && !inAllow
}

func skipped(skips []Skip, w Window, t time.Time) bool {
	date := t.Format(DateLayout)
	for _, s := range skips {
		if s.Date == date && s.Window == w {
			return true
		}
	}
	return false
}

// EnforcedWithin reports whether Enforced(ws, ·) holds at any instant in
// [t, t+lead] (exact, since windows have minute granularity).
func EnforcedWithin(ws []Window, t time.Time, lead time.Duration) bool {
	return EnforcedWithinSkipping(ws, nil, t, lead)
}

// EnforcedWithinSkipping is EnforcedWithin with the occurrences in skips cancelled.
func EnforcedWithinSkipping(ws []Window, skips []Skip, t time.Time, lead time.Duration) bool {
	for d := time.Duration(0); d <= lead; d += time.Minute {
		if EnforcedSkipping(ws, skips, t.Add(d)) {
			return true
		}
	}
	return false
}

// OccurrenceStart is when the window opens on the local date of day, or false
// if it doesn't run that day (or the start time doesn't exist that day).
func (w Window) OccurrenceStart(day time.Time) (time.Time, bool) {
	if w.Days&(1<<uint(day.Weekday())) == 0 {
		return time.Time{}, false
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), w.Start/60, w.Start%60, 0, 0, day.Location())
	return start, start.Hour()*60+start.Minute() == w.Start
}

// NextOccurrence is the first occurrence of the window that hasn't closed yet
// at t (it may be open now), as the date it falls on and its opening time.
func (w Window) NextOccurrence(t time.Time) (string, time.Time, bool) {
	for i := 0; i <= 8; i++ {
		day := t.AddDate(0, 0, i)
		start, ok := w.OccurrenceStart(day)
		if !ok {
			continue
		}
		end := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location()).Add(time.Duration(w.End) * time.Minute)
		if end.After(t) {
			return day.Format(DateLayout), start, true
		}
	}
	return "", time.Time{}, false
}

// Weakens reports whether replacing the windows from with to would leave the
// block off at some instant in [t, t+lead] when it would otherwise be on. The
// CLI refuses such schedule changes (adding an allow window, removing a block
// window or the last allow window) within EditFreeze, so changing a schedule
// can't end a block early or keep it from starting.
func Weakens(from, to []Window, t time.Time, lead time.Duration) bool {
	for d := time.Duration(0); d <= lead; d += time.Minute {
		at := t.Add(d)
		if Enforced(from, at) && !Enforced(to, at) {
			return true
		}
	}
	return false
}

// EditFreeze is how long before a window opens that its block is frozen: the
// CLI refuses edits that could weaken it (changing its lists or mode, removing
// the schedule or the block) from this lead time until the window closes, so
// a block can't be gutted moments before it is due to start.
const EditFreeze = 2 * time.Hour

// ActiveWithin reports whether the window is open at any instant in
// [t, t+lead]. Windows have minute granularity, so checking each minute in the
// range is exact.
func (w Window) ActiveWithin(t time.Time, lead time.Duration) bool {
	for d := time.Duration(0); d <= lead; d += time.Minute {
		if w.ActiveAt(t.Add(d)) {
			return true
		}
	}
	return false
}

// dayNames maps the abbreviations users type to day bits.
var dayNames = map[string]int{
	"sun": Sunday, "mon": Monday, "tue": Tuesday, "wed": Wednesday,
	"thu": Thursday, "fri": Friday, "sat": Saturday,
}

// orderedDays is used when formatting a mask back to text.
var orderedDays = []struct {
	name string
	bit  int
}{
	{"mon", Monday}, {"tue", Tuesday}, {"wed", Wednesday}, {"thu", Thursday},
	{"fri", Friday}, {"sat", Saturday}, {"sun", Sunday},
}

// ParseDays turns a day specification into a bitmask. Accepted forms:
//
//	"daily" / "everyday" / "all"     → every day
//	"weekdays"                       → Mon–Fri
//	"weekends"                       → Sat, Sun
//	"mon-fri"                        → a range
//	"mon,wed,fri"                    → a list
//
// Ranges and lists may be combined with commas (e.g. "mon-thu,sun").
func ParseDays(spec string) (int, error) {
	spec = strings.ToLower(strings.TrimSpace(spec))
	if spec == "" {
		return 0, fmt.Errorf("empty day specification")
	}
	switch spec {
	case "daily", "everyday", "all":
		return AllDays, nil
	case "weekdays", "weekday":
		return Weekdays, nil
	case "weekends", "weekend":
		return Weekend, nil
	}

	mask := 0
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "-") {
			ends := strings.SplitN(part, "-", 2)
			from, ok1 := dayNames[strings.TrimSpace(ends[0])]
			to, ok2 := dayNames[strings.TrimSpace(ends[1])]
			if !ok1 || !ok2 {
				return 0, fmt.Errorf("invalid day range %q", part)
			}
			mask |= dayRange(from, to)
		} else {
			bit, ok := dayNames[part]
			if !ok {
				return 0, fmt.Errorf("invalid day %q (use mon,tue,...,sun)", part)
			}
			mask |= bit
		}
	}
	if mask == 0 {
		return 0, fmt.Errorf("no valid days in %q", spec)
	}
	return mask, nil
}

// dayRange returns the bitmask covering from..to inclusive, walking the week
// forward from `from` (so "fri-mon" wraps across the weekend).
func dayRange(from, to int) int {
	// Convert bits back to weekday indices.
	start := bitIndex(from)
	end := bitIndex(to)
	mask := 0
	for i := 0; i < 7; i++ {
		d := (start + i) % 7
		mask |= 1 << uint(d)
		if d == end {
			break
		}
	}
	return mask
}

func bitIndex(bit int) int {
	for i := 0; i < 7; i++ {
		if bit == 1<<uint(i) {
			return i
		}
	}
	return 0
}

// FormatDays renders a mask back to a compact, human-readable string.
func FormatDays(mask int) string {
	switch mask {
	case AllDays:
		return "daily"
	case Weekdays:
		return "weekdays"
	case Weekend:
		return "weekends"
	}
	var parts []string
	for _, d := range orderedDays {
		if mask&d.bit != 0 {
			parts = append(parts, d.name)
		}
	}
	return strings.Join(parts, ",")
}

// ParseTimeOfDay parses "HH:MM" (24-hour) into minutes since midnight.
func ParseTimeOfDay(s string) (int, error) {
	s = strings.TrimSpace(s)
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid time %q (want HH:MM)", s)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, fmt.Errorf("invalid hour in %q", s)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, fmt.Errorf("invalid minute in %q", s)
	}
	return h*60 + m, nil
}

// ParseEndTime is ParseTimeOfDay for a window's end, which may also be "24:00"
// (the end of the day), so a window can run up to midnight with no gap.
func ParseEndTime(s string) (int, error) {
	if strings.TrimSpace(s) == "24:00" {
		return 24 * 60, nil
	}
	return ParseTimeOfDay(s)
}

// FormatMinutes renders minutes-since-midnight as "HH:MM".
func FormatMinutes(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}
