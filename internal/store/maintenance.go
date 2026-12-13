package store

// Database housekeeping: rows nobody can see any more are
// removed on every cleanup pass, and the database is optimized on the period
// set in Settings (SQLite: checkpoint, VACUUM, optimize; PostgreSQL: VACUUM
// ANALYZE of KubeBound's own tables).

import (
	"context"
	"fmt"
	"time"
)

// MaintenanceStatus is the result of the last optimize run (settings key
// "db_maintenance_status"), shown in Settings.
type MaintenanceStatus struct {
	LastRun    time.Time        `json:"lastRun"`
	DurationMs int64            `json:"durationMs"`
	SizeBefore int64            `json:"sizeBefore"`
	SizeAfter  int64            `json:"sizeAfter"`
	Removed    map[string]int64 `json:"removed"`
	Error      string           `json:"error,omitempty"`
}

const maintenanceStatusKey = "db_maintenance_status"

// LoadMaintenanceStatus returns the last optimize result (zero if never run).
func (s *Store) LoadMaintenanceStatus(ctx context.Context) (MaintenanceStatus, error) {
	var st MaintenanceStatus
	err := s.GetSetting(ctx, maintenanceStatusKey, &st)
	return st, err
}

// SaveMaintenanceStatus stores the last optimize result.
func (s *Store) SaveMaintenanceStatus(ctx context.Context, st MaintenanceStatus) error {
	return s.PutSetting(ctx, maintenanceStatusKey, st)
}

// orphanQueries delete rows that no page shows: they point to something that
// no longer exists, or they are expired helper rows. Each is safe at any time.
// args gets "now" and the session idle time-out.
var orphanQueries = []struct {
	name string
	sql  string
	args func(now time.Time, idle time.Duration) []any
}{
	{"expired sessions", `DELETE FROM sessions WHERE expires_at < $1 OR last_seen_at < $2`,
		func(now time.Time, idle time.Duration) []any { return []any{now, now.Add(-idle)} }},
	// Login limits look back 15 minutes; older failures are not needed.
	{"old failed logins", `DELETE FROM login_failures WHERE at < $1`,
		func(now time.Time, _ time.Duration) []any { return []any{now.Add(-24 * time.Hour)} }},
	{"grants on deleted templates", `DELETE FROM grants WHERE object_type = 'template' AND object_id NOT IN (SELECT id FROM templates)`, nil},
	{"grants on deleted SKUs", `DELETE FROM grants WHERE object_type = 'sku' AND object_id NOT IN (SELECT id FROM skus)`, nil},
	{"grants on deleted apps", `DELETE FROM grants WHERE object_type = 'app' AND object_id NOT IN (SELECT id FROM apps)`, nil},
	{"grants of deleted users", `DELETE FROM grants WHERE subject_kind = 'user' AND subject_id NOT IN (SELECT id::text FROM users)`, nil},
	{"roles of deleted users", `DELETE FROM role_bindings WHERE subject_kind = 'user' AND subject_id NOT IN (SELECT id::text FROM users)`, nil},
	{"quotas of deleted users", `DELETE FROM quotas WHERE subject_kind = 'user' AND subject_id NOT IN (SELECT id::text FROM users)`, nil},
}

// RemoveOrphans deletes invisible leftover rows and returns how many of each.
func (s *Store) RemoveOrphans(ctx context.Context, now time.Time, sessionIdle time.Duration) (map[string]int64, error) {
	removed := map[string]int64{}
	for _, q := range orphanQueries {
		var args []any
		if q.args != nil {
			args = q.args(now, sessionIdle)
		}
		tag, err := s.pool.Exec(ctx, q.sql, args...)
		if err != nil {
			return removed, fmt.Errorf("%s: %w", q.name, err)
		}
		if n := tag.RowsAffected(); n > 0 {
			removed[q.name] = n
		}
	}
	return removed, nil
}

// DatabaseSize returns the size in bytes (SQLite: file pages; PostgreSQL: the database).
func (s *Store) DatabaseSize(ctx context.Context) (int64, error) {
	var n int64
	if s.lite != nil {
		err := s.lite.QueryRowContext(ctx, `SELECT page_count * page_size FROM pragma_page_count, pragma_page_size`).Scan(&n)
		return n, err
	}
	err := s.pg.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&n)
	return n, err
}

// Optimize compacts and re-analyzes the database. SQLite: write the WAL back
// and empty it, VACUUM (rebuilds the file without free pages), PRAGMA optimize
// (refresh query-planner statistics). PostgreSQL: VACUUM (ANALYZE) on
// KubeBound's own tables (frees dead rows for reuse, refreshes statistics);
// autovacuum keeps doing its normal work too.
func (s *Store) Optimize(ctx context.Context) error {
	if s.lite != nil {
		for _, q := range []string{`PRAGMA wal_checkpoint(TRUNCATE)`, `VACUUM`, `PRAGMA optimize`, `PRAGMA wal_checkpoint(TRUNCATE)`} {
			if _, err := s.lite.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("%s: %w", q, err)
			}
		}
		return nil
	}
	for _, t := range append(tableNames(), "sessions", "login_failures") {
		if _, err := s.pg.Exec(ctx, "VACUUM (ANALYZE) "+t); err != nil {
			return fmt.Errorf("vacuum %s: %w", t, err)
		}
	}
	return nil
}

func tableNames() []string {
	names := make([]string, len(backupTables))
	for i, t := range backupTables {
		names[i] = t.name
	}
	return names
}
