package db

import (
	"fmt"
	"time"

	"github.com/brunodcdo/open-turkey/internal/schedule"
)

// AddScheduleSkip cancels one occurrence (on date, schedule.DateLayout) of a
// recurring block window. Skips more than a day old are pruned.
func (d *DB) AddScheduleSkip(name string, s schedule.Skip, now time.Time) error {
	id, err := d.getBlockID(name)
	if err != nil {
		return err
	}
	if _, err := d.conn.Exec(`DELETE FROM schedule_skips WHERE date < ?`, now.AddDate(0, 0, -1).Format(schedule.DateLayout)); err != nil {
		return err
	}
	_, err = d.conn.Exec(`
		INSERT INTO schedule_skips (block_id, date, days_mask, start_min, end_min) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING
	`, id, s.Date, s.Window.Days, s.Window.Start, s.Window.End)
	if err != nil {
		return fmt.Errorf("failed to skip schedule of '%s': %w", name, err)
	}
	return nil
}

// ScheduleSkips lists a block's skipped occurrences, soonest first.
func (d *DB) ScheduleSkips(name string) ([]schedule.Skip, error) {
	all, err := d.AllScheduleSkips()
	return all[name], err
}

// AllScheduleSkips lists every block's skipped occurrences, by block name.
func (d *DB) AllScheduleSkips() (map[string][]schedule.Skip, error) {
	rows, err := d.conn.Query(`
		SELECT b.name, k.date, k.days_mask, k.start_min, k.end_min FROM schedule_skips k
		JOIN blocks b ON b.id = k.block_id ORDER BY k.date, k.start_min
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]schedule.Skip{}
	for rows.Next() {
		var name string
		var s schedule.Skip
		if err := rows.Scan(&name, &s.Date, &s.Window.Days, &s.Window.Start, &s.Window.End); err != nil {
			return nil, err
		}
		out[name] = append(out[name], s)
	}
	return out, rows.Err()
}

// RemoveScheduleSkip restores a skipped occurrence. It reports whether one existed.
func (d *DB) RemoveScheduleSkip(name string, s schedule.Skip) (bool, error) {
	id, err := d.getBlockID(name)
	if err != nil {
		return false, err
	}
	res, err := d.conn.Exec(`
		DELETE FROM schedule_skips WHERE block_id = ? AND date = ? AND days_mask = ? AND start_min = ? AND end_min = ?
	`, id, s.Date, s.Window.Days, s.Window.Start, s.Window.End)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
