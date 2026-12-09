// bypass.go — temporary emergency bypasses for critical app groups.
//
// A row means "don't kill this group's processes until `until`". Rows only
// ever come from the CLI's bypass command (after the typing challenge); the
// groups themselves are fixed in blocker.CriticalGroups.
package db

import "fmt"

// SetBypass pauses process killing for a critical group until the Unix time.
func (d *DB) SetBypass(group string, until int64) error {
	_, err := d.conn.Exec(
		`INSERT INTO critical_bypass (grp, until) VALUES (?, ?)
		 ON CONFLICT(grp) DO UPDATE SET until = excluded.until`, group, until)
	if err != nil {
		return fmt.Errorf("failed to set bypass for '%s': %w", group, err)
	}
	return nil
}

// ActiveBypasses returns group -> expiry for every bypass still running at
// the given Unix time, and drops expired rows.
func (d *DB) ActiveBypasses(now int64) (map[string]int64, error) {
	if _, err := d.conn.Exec("DELETE FROM critical_bypass WHERE until <= ?", now); err != nil {
		return nil, err
	}
	rows, err := d.conn.Query("SELECT grp, until FROM critical_bypass")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var g string
		var u int64
		if err := rows.Scan(&g, &u); err != nil {
			return nil, err
		}
		out[g] = u
	}
	return out, rows.Err()
}
