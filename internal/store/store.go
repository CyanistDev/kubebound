// Package store is the only place that talks to the database: the bundled
// SQLite file (default) or an external PostgreSQL (see db.go). Each file holds
// the queries for one area (users, sessions, templates, SKUs, grants, audit).
// Queries are plain SQL in PostgreSQL syntax; functions return plain structs.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "modernc.org/sqlite" // driver "sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

//go:embed migrations_sqlite/*.sql
var migrationsSQLite embed.FS

// Database types (DB_TYPE).
const (
	Bundled    = "bundled"
	PostgreSQL = "postgresql"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when a unique value (e.g. a name) is already taken.
var ErrConflict = errors.New("already exists")

// Store wraps the database. pool is used by the query functions; pg or lite
// is set depending on the database type.
type Store struct {
	pool querier
	kind string
	pg   *pgxpool.Pool
	lite *sql.DB
	// litePath is the bundled database file (copies before updates go next to it).
	litePath string
	locks    keyedMutex
}

// Kind returns Bundled or PostgreSQL.
func (s *Store) Kind() string { return s.kind }

// Open connects to PostgreSQL (url) and checks the connection.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return &Store{pool: pgDB{pool}, kind: PostgreSQL, pg: pool}, nil
}

// OpenSQLite opens (creating if needed) the bundled database file.
func OpenSQLite(ctx context.Context, path string) (*Store, error) {
	registerSQLiteFunctions()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("database folder: %w", err)
	}
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(8)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	os.Chmod(path, 0o600) //nolint:errcheck // best effort: only the KubeBound user reads the file
	return &Store{pool: sqliteDB{db}, kind: Bundled, lite: db, litePath: path}, nil
}

// Close closes the database.
func (s *Store) Close() {
	if s.pg != nil {
		s.pg.Close()
	}
	if s.lite != nil {
		s.lite.Close()
	}
}

// Ping checks the database (readiness probe).
func (s *Store) Ping(ctx context.Context) error {
	if s.lite != nil {
		return s.lite.PingContext(ctx)
	}
	return s.pg.Ping(ctx)
}

// inTx runs fn in a transaction.
func (s *Store) inTx(ctx context.Context, fn func(tx querier) error) error {
	if s.lite != nil {
		return sqliteTx(ctx, s.lite, fn)
	}
	return pgTx(ctx, s.pg, fn)
}

// notFound turns pgx.ErrNoRows into ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// conflict turns a unique-violation into ErrConflict.
func conflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return err
}

// nullID stores an empty user id as NULL: built-ins and other system work have no user.
func nullID(id string) any {
	if id == "" {
		return nil
	}
	return id
}
