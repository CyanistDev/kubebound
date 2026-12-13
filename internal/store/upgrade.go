package store

// Database versions and safe updates.
//
// Every migration file starts with "-- app: x.y.z", the KubeBound version that brought it. So a database
// "needs" the app version of its newest applied migration. At start-up:
//  1. a database newer than this KubeBound knows is refused before anything is copied or changed;
//  2. SQLite: before pending updates the file is copied to <data>/backups (newest 5 kept); no copy = no update;
//  3. a failed update puts the copy back (SQLite) or is rolled back (PostgreSQL: one transaction per update),
//     and KubeBound stops with the reason, so it never runs on a half-updated database;
//  4. the running version is recorded as last_app_version.

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// keepCopies is how many pre-update copies of the bundled database are kept.
const keepCopies = 5

// DatabaseTooNewError: the database was updated by a newer KubeBound than this one.
type DatabaseTooNewError struct {
	Have, Known int64  // the database's version and the newest this KubeBound knows
	NeedsApp    string // KubeBound version the database needs, when this binary can tell
	LastApp     string // KubeBound version that last started on it
	App         string // this KubeBound
}

func (e *DatabaseTooNewError) Error() string {
	msg := fmt.Sprintf("the database is newer than this KubeBound %s (database version %d, this version knows up to %d)", e.App, e.Have, e.Known)
	if e.LastApp != "" {
		msg += "; it was last used by KubeBound " + e.LastApp
	}
	return msg + ". Start that version or a newer one, or restore a backup taken with this version. Nothing was changed."
}

// BackupTooNewError: the backup was made on a newer database than this KubeBound knows.
type BackupTooNewError struct {
	Have, Known int64
	App         string // KubeBound version that made the backup
}

func (e *BackupTooNewError) Error() string {
	return fmt.Sprintf("this backup was made by KubeBound %s on database version %d; this KubeBound knows up to %d. Update KubeBound first; nothing was changed", e.App, e.Have, e.Known)
}

// SchemaInfo describes the database's version (shown on Settings and in GET /version).
type SchemaInfo struct {
	Kind            string `json:"kind"`
	Version         int64  `json:"version"`
	LatestKnown     int64  `json:"latestKnown"`
	NeedsAppVersion string `json:"needsAppVersion"`
	LastAppVersion  string `json:"lastAppVersion"`
}

// Migrate brings the database up to date for KubeBound appVersion (see the top of this file).
func (s *Store) Migrate(ctx context.Context, appVersion string) error {
	files, err := s.migrationFiles()
	if err != nil {
		return err
	}
	return s.migrateFS(ctx, files, appVersion)
}

func (s *Store) migrationFiles() (fs.FS, error) {
	if s.lite != nil {
		return fs.Sub(migrationsSQLite, "migrations_sqlite")
	}
	return fs.Sub(migrations, "migrations")
}

func (s *Store) migrateFS(ctx context.Context, files fs.FS, appVersion string) error {
	// 1. What the database has and what this KubeBound knows.
	have, err := s.schemaVersion(ctx)
	if err != nil {
		return err
	}
	apps, known, err := migrationApps(files)
	if err != nil {
		return err
	}
	if have > known {
		return &DatabaseTooNewError{Have: have, Known: known, NeedsApp: apps[have], LastApp: s.meta(ctx, "last_app_version"), App: appVersion}
	}

	// 2. Bring it up to date (SQLite: copy first, put the copy back on failure).
	if have < known {
		if s.lite != nil {
			err = s.updateSQLite(ctx, files, have, known)
		} else {
			err = s.updatePostgres(ctx, files)
		}
		if err != nil {
			return err
		}
	}

	// 3. Remember which KubeBound runs on it (the meta table exists from migration 16 on).
	return s.setMeta(ctx, "last_app_version", appVersion)
}

// updateSQLite copies the database file, runs the updates and puts the copy back when one fails.
func (s *Store) updateSQLite(ctx context.Context, files fs.FS, have, known int64) error {
	provider, err := goose.NewProvider(goose.DialectSQLite3, s.lite, files)
	if err != nil {
		return fmt.Errorf("prepare database updates: %w", err)
	}
	copyPath := ""
	if have > 0 { // a new, empty database needs no copy
		copyPath, err = s.copySQLite(ctx, have, known)
		if err != nil {
			return fmt.Errorf("copy the database before updating it: %w; nothing was changed", err)
		}
	}
	if _, err := provider.Up(ctx); err != nil {
		if copyPath == "" {
			return fmt.Errorf("database update failed: %w", err)
		}
		if restoreErr := s.restoreSQLite(copyPath); restoreErr != nil {
			return fmt.Errorf("database update failed: %w; putting the copy back ALSO failed (%w): restore %s by hand", err, restoreErr, copyPath)
		}
		return fmt.Errorf("database update failed: %w; the database was restored from %s, nothing was changed", err, copyPath)
	}
	if copyPath != "" {
		pruneCopies(filepath.Dir(copyPath), keepCopies)
	}
	return nil
}

// copySQLite writes a consistent copy with VACUUM INTO and returns its path.
func (s *Store) copySQLite(ctx context.Context, have, known int64) (string, error) {
	dir := filepath.Join(filepath.Dir(s.litePath), "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf("pre-update-%d-to-%d-%s.db", have, known, time.Now().UTC().Format("20060102T150405Z"))
	path := filepath.Join(dir, name)
	if _, err := s.lite.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		os.Remove(path) //nolint:errcheck // a half-written copy is useless
		return "", err
	}
	return path, nil
}

// restoreSQLite closes the database and puts the copy back in its place. The store is unusable afterwards;
// the caller stops KubeBound.
func (s *Store) restoreSQLite(copyPath string) error {
	if err := s.lite.Close(); err != nil {
		return err
	}
	if err := copyFile(copyPath, s.litePath); err != nil {
		return err
	}
	for _, leftover := range []string{s.litePath + "-wal", s.litePath + "-shm"} {
		if err := os.Remove(leftover); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// updatePostgres runs the updates under an advisory lock (one replica updates; the others wait). Each update
// runs in its own transaction, so a failing one leaves the database at the version before it.
func (s *Store) updatePostgres(ctx context.Context, files fs.FS) error {
	db := stdlib.OpenDBFromPool(s.pg)
	defer db.Close()
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return fmt.Errorf("database update lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("prepare database updates: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("database update failed (the failed step was rolled back; earlier steps of this start stay): %w", err)
	}
	return nil
}

// SchemaInfo reports the database's version and the KubeBound versions that go with it.
func (s *Store) SchemaInfo(ctx context.Context) (SchemaInfo, error) {
	files, err := s.migrationFiles()
	if err != nil {
		return SchemaInfo{}, err
	}
	apps, known, err := migrationApps(files)
	if err != nil {
		return SchemaInfo{}, err
	}
	have, err := s.schemaVersion(ctx)
	if err != nil {
		return SchemaInfo{}, err
	}
	return SchemaInfo{Kind: s.kind, Version: have, LatestKnown: known, NeedsAppVersion: apps[have], LastAppVersion: s.meta(ctx, "last_app_version")}, nil
}

// schemaVersion is the newest applied migration (0 for a new database).
func (s *Store) schemaVersion(ctx context.Context) (int64, error) {
	var exists bool
	var err error
	if s.lite != nil {
		var n int
		err = s.lite.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'goose_db_version'`).Scan(&n)
		exists = n > 0
	} else {
		err = s.pg.QueryRow(ctx, `SELECT to_regclass('goose_db_version') IS NOT NULL`).Scan(&exists)
	}
	if err != nil || !exists {
		return 0, err
	}
	var version sql.NullInt64
	q := `SELECT max(version_id) FROM goose_db_version WHERE is_applied`
	if s.lite != nil {
		err = s.lite.QueryRowContext(ctx, q).Scan(&version)
	} else {
		err = s.pg.QueryRow(ctx, q).Scan(&version)
	}
	return version.Int64, err
}

// meta reads one value from kubebound_meta ("" when missing, also before migration 16).
func (s *Store) meta(ctx context.Context, key string) string {
	var value string
	if err := s.pool.QueryRow(ctx, `SELECT value FROM kubebound_meta WHERE key = $1`, key).Scan(&value); err != nil {
		return ""
	}
	return value
}

func (s *Store) setMeta(ctx context.Context, key, value string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO kubebound_meta (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("record the app version in the database: %w", err)
	}
	return nil
}

// migrationApps reads the "-- app: x.y.z" header of every migration: version → app, and the newest version.
func migrationApps(files fs.FS) (map[int64]string, int64, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, 0, err
	}
	apps := map[int64]string{}
	var newest int64
	for _, entry := range entries {
		number, _, ok := strings.Cut(entry.Name(), "_")
		version, err := strconv.ParseInt(number, 10, 64)
		if !ok || err != nil || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		f, err := files.Open(entry.Name())
		if err != nil {
			return nil, 0, err
		}
		line, _ := bufio.NewReader(f).ReadString('\n')
		_ = f.Close() // read only
		apps[version] = strings.TrimSpace(strings.TrimPrefix(line, "-- app:"))
		if version > newest {
			newest = version
		}
	}
	return apps, newest, nil
}

// pruneCopies keeps the newest `keep` pre-update copies in dir (by the time at the end of their name).
func pruneCopies(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var copies []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "pre-update-") && strings.HasSuffix(e.Name(), ".db") {
			copies = append(copies, e.Name())
		}
	}
	stamp := func(name string) string { return name[strings.LastIndex(name, "-")+1:] }
	sort.Slice(copies, func(i, j int) bool { return stamp(copies[i]) < stamp(copies[j]) })
	for len(copies) > keep {
		os.Remove(filepath.Join(dir, copies[0])) //nolint:errcheck // best effort
		copies = copies[1:]
	}
}

// compareVersions compares x.y.z versions numerically (-1, 0, 1); non-numbers ("dev") count as 0. A numeric "-P"
// (old patch releases after the renumbering, 0.0.8-3 = 0.8.3) is a fourth number: 0.0.8 < 0.0.8-1 < 0.0.9.
func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionParts(v string) []string {
	main, patch, found := strings.Cut(v, "-")
	parts := strings.Split(main, ".")
	if found {
		parts = append(parts, patch)
	}
	return parts
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
