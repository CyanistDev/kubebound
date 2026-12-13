package store

// Move a bundled (SQLite) install to PostgreSQL (docs/guide/operate/postgresql.md): everything is copied into a
// new, empty PostgreSQL database and counted again, or nothing is saved. The SQLite file is opened read-only and
// never changed, so going back is just starting the app on it again. Values are copied as stored: secrets stay
// encrypted with the same ENCRYPTION_KEYS, password and API-key hashes stay hashes.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// CopyRefused says why the copy did not start or was not saved. Its text never holds a stored value or the
// database address, so it is safe to print.
type CopyRefused struct{ Reason string }

func (e *CopyRefused) Error() string { return e.Reason }

// tablesThatMustBeEmpty: the PostgreSQL database counts as new while these hold no rows (the app never ran on it).
var tablesThatMustBeEmpty = []string{"users", "templates", "skus", "apps", "audit_events"}

// CopyToPostgres copies the bundled database at sqlitePath into the PostgreSQL database at pgURL and returns the
// rows per table. appVersion is recorded with the new database's migrations.
func CopyToPostgres(ctx context.Context, sqlitePath, pgURL, appVersion string) (map[string]int, error) {
	// 1. The SQLite file, read-only, at this version's newest database version.
	if info, err := os.Stat(sqlitePath); err != nil || info.IsDir() {
		return nil, &CopyRefused{"No bundled database at " + sqlitePath + ". Run this with the app's data volume mounted (DB_PATH)."}
	}
	src, err := openSQLiteReadOnly(ctx, sqlitePath)
	if err != nil {
		return nil, &CopyRefused{"The bundled database cannot be opened read-only: " + err.Error()}
	}
	defer src.Close()
	have, err := src.schemaVersion(ctx)
	if err != nil {
		return nil, &CopyRefused{"The bundled database version cannot be read: " + err.Error()}
	}
	files, err := src.migrationFiles()
	if err != nil {
		return nil, err
	}
	_, newest, err := migrationApps(files)
	if err != nil {
		return nil, err
	}
	if have != newest {
		return nil, &CopyRefused{fmt.Sprintf("The bundled database is at version %d, this KubeBound expects %d. "+
			"Start this version once on the bundled database (it updates it), stop it, then copy.", have, newest)}
	}

	// 2. PostgreSQL: reachable, the tables made by the normal migrations, and still empty.
	dst, err := Open(ctx, pgURL)
	if err != nil {
		return nil, &CopyRefused{"PostgreSQL cannot be reached with DATABASE_URL (check host, port, database name, user and password)."}
	}
	defer dst.Close()
	if err := dst.Migrate(ctx, appVersion); err != nil {
		return nil, &CopyRefused{"PostgreSQL: the tables could not be created: " + safeDBError(err)}
	}
	for _, table := range tablesThatMustBeEmpty {
		var n int
		if err := dst.pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil {
			return nil, &CopyRefused{"PostgreSQL: table " + table + " cannot be read: " + safeDBError(err)}
		}
		if n > 0 {
			return nil, &CopyRefused{"The PostgreSQL database already holds data (table " + table + "). Use a new, empty database."}
		}
	}

	// 3. Everything through the portable backup format: written from SQLite, restored into PostgreSQL in one
	// transaction. A temporary file keeps the memory use to one copy of the data.
	tmp, err := os.CreateTemp("", "kubebound-copy-*.json")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // temporary file; best effort
	defer tmp.Close()
	header := BackupHeader{AppVersion: appVersion, CreatedAt: time.Now().UTC(), CreatedBy: "copy-to-postgres", HelmCharts: true}
	if err := src.WriteBackup(ctx, tmp, header); err != nil {
		return nil, &CopyRefused{"Reading the bundled database failed: " + safeDBError(err)}
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	var b Backup
	if err := json.NewDecoder(tmp).Decode(&b); err != nil {
		return nil, err
	}
	if _, err := dst.RestoreBackup(ctx, &b); err != nil {
		return nil, &CopyRefused{"Nothing was saved in PostgreSQL: " + safeDBError(err)}
	}

	// 4. Count every table on both sides.
	counts := map[string]int{}
	var differ []string
	for _, t := range backupTables {
		var from, to int
		if err := src.pool.QueryRow(ctx, "SELECT count(*) FROM "+t.name).Scan(&from); err != nil {
			return nil, err
		}
		if err := dst.pool.QueryRow(ctx, "SELECT count(*) FROM "+t.name).Scan(&to); err != nil {
			return nil, err
		}
		counts[t.name] = to
		if from != to {
			differ = append(differ, fmt.Sprintf("%s (bundled %d, PostgreSQL %d)", t.name, from, to))
		}
	}
	if len(differ) > 0 {
		return counts, &CopyRefused{"The copy is incomplete: " + strings.Join(differ, ", ") +
			". Do not use this PostgreSQL database; drop it, create a new one and copy again."}
	}
	return counts, nil
}

// openSQLiteReadOnly opens the bundled database so that SQLite refuses every change.
func openSQLiteReadOnly(ctx context.Context, path string) (*Store, error) {
	registerSQLiteFunctions()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(10000)")
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{pool: sqliteDB{db}, kind: Bundled, lite: db, litePath: path}, nil
}

// safeDBError keeps the part of a database error that names the problem, without values: PostgreSQL's messages
// can quote row values (e.g. "Key (username)=(alice) already exists"), so only the table, row number and SQL
// state are kept.
func safeDBError(err error) string {
	var pgErr interface{ SQLState() string }
	text := err.Error()
	where := text
	if i := strings.Index(text, ": "); i > 0 {
		where = text[:i] // "users row 12" from RestoreBackup, "backup users" from WriteBackup
	}
	if errors.As(err, &pgErr) {
		return where + " (database error " + pgErr.SQLState() + ")"
	}
	return where
}
