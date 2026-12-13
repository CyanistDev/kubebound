package store

// Two databases behind one small interface (querier):
//   - PostgreSQL (DB_TYPE=postgresql): pgx, unchanged behaviour.
//   - SQLite (DB_TYPE=bundled, the default): database/sql with the
//     pure-Go modernc driver. sqliteDB translates the few PostgreSQL-only parts
//     of the queries (see rewriteSQLite) and converts values both ways, so the
//     query code in this package is written once, in PostgreSQL syntax.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"modernc.org/sqlite"
)

// Row is one result row (pgx.Row satisfies it).
type Row interface{ Scan(dest ...any) error }

// Rows is a result set (pgx.Rows satisfies it).
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Close()
	Err() error
}

// querier is what the store functions use: the database or a transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) Row
}

// queryList runs a query and scans every row with scan: the one way store code reads a list (always [] for none).
func queryList[T any](ctx context.Context, q querier, scan func(Row) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func scanString(r Row) (string, error) {
	var s string
	err := r.Scan(&s)
	return s, err
}

// ---------- PostgreSQL ----------

type pgQuerier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type pgDB struct{ q pgQuerier }

func (d pgDB) Exec(ctx context.Context, q string, args ...any) (pgconn.CommandTag, error) {
	return d.q.Exec(ctx, q, args...)
}
func (d pgDB) Query(ctx context.Context, q string, args ...any) (Rows, error) {
	rows, err := d.q.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return rows, nil
}
func (d pgDB) QueryRow(ctx context.Context, q string, args ...any) Row {
	return d.q.QueryRow(ctx, q, args...)
}

func pgTx(ctx context.Context, pool *pgxpool.Pool, fn func(querier) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(pgDB{tx}) })
}

// ---------- SQLite ----------

type sqlRunner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type sqliteDB struct{ r sqlRunner }

func (d sqliteDB) Exec(ctx context.Context, q string, args ...any) (pgconn.CommandTag, error) {
	res, err := d.r.ExecContext(ctx, rewriteSQLite(q), sqliteArgs(args)...)
	if err != nil {
		return pgconn.CommandTag{}, sqliteErr(err)
	}
	n, _ := res.RowsAffected()
	return pgconn.NewCommandTag(fmt.Sprintf("EXEC %d", n)), nil
}

func (d sqliteDB) Query(ctx context.Context, q string, args ...any) (Rows, error) {
	rows, err := d.r.QueryContext(ctx, rewriteSQLite(q), sqliteArgs(args)...)
	if err != nil {
		return nil, sqliteErr(err)
	}
	return &sqliteRows{rows: rows}, nil
}

func (d sqliteDB) QueryRow(ctx context.Context, q string, args ...any) Row {
	rows, err := d.Query(ctx, q, args...)
	return &sqliteRow{rows: rows, err: err}
}

type sqliteRows struct {
	rows *sql.Rows
	err  error
}

func (r *sqliteRows) Next() bool { return r.err == nil && r.rows.Next() }
func (r *sqliteRows) Close()     { r.rows.Close() }
func (r *sqliteRows) Err() error {
	if r.err != nil {
		return r.err
	}
	return sqliteErr(r.rows.Err())
}
func (r *sqliteRows) Scan(dest ...any) error {
	raw := make([]any, len(dest))
	ptrs := make([]any, len(dest))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	if err := r.rows.Scan(ptrs...); err != nil {
		return err
	}
	for i, d := range dest {
		if err := assign(d, raw[i]); err != nil {
			return fmt.Errorf("column %d: %w", i+1, err)
		}
	}
	return nil
}

type sqliteRow struct {
	rows Rows
	err  error
}

func (r *sqliteRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	defer r.rows.Close()
	if !r.rows.Next() {
		if err := r.rows.Err(); err != nil {
			return err
		}
		return pgx.ErrNoRows
	}
	if err := r.rows.Scan(dest...); err != nil {
		return err
	}
	return r.rows.Err()
}

func sqliteTx(ctx context.Context, db *sql.DB, fn func(querier) error) error {
	tx, err := db.BeginTx(ctx, nil) // BEGIN IMMEDIATE (_txlock in the DSN)
	if err != nil {
		return sqliteErr(err)
	}
	if err := fn(sqliteDB{tx}); err != nil {
		tx.Rollback() //nolint:errcheck
		return err
	}
	return sqliteErr(tx.Commit())
}

// sqliteTimeFormat: fixed width UTC, so stored times sort as text.
const sqliteTimeFormat = "2006-01-02 15:04:05.000000+00:00"

var (
	reParam   = regexp.MustCompile(`\$(\d+)`)
	reCast    = regexp.MustCompile(`::(text|uuid|jsonb|integer|int|bigint|date)\b`)
	reAny     = regexp.MustCompile(`=\s*ANY\(\?(\d+)\)`)
	reILike   = regexp.MustCompile(`\bILIKE\b`)
	rewritten sync.Map
)

// rewriteSQLite turns the PostgreSQL syntax used in this package into SQLite:
// $1 → ?1, casts dropped, ILIKE → LIKE (case-insensitive in SQLite),
// "= ANY($n)" over a list → IN (json_each). now() and gen_random_uuid() exist
// as registered functions (registerSQLiteFunctions).
func rewriteSQLite(q string) string {
	if v, ok := rewritten.Load(q); ok {
		return v.(string)
	}
	out := reParam.ReplaceAllString(q, "?$1")
	out = reCast.ReplaceAllString(out, "")
	out = reILike.ReplaceAllString(out, "LIKE")
	out = reAny.ReplaceAllString(out, "IN (SELECT value FROM json_each(?$1))")
	rewritten.Store(q, out)
	return out
}

// sqliteArgs converts argument values: times → fixed UTC text, string lists →
// JSON, JSON documents → TEXT (binary data such as hashes and chart archives
// stays BLOB).
func sqliteArgs(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case time.Time:
			out[i] = v.UTC().Format(sqliteTimeFormat)
		case *time.Time:
			if v == nil {
				out[i] = nil
			} else {
				out[i] = v.UTC().Format(sqliteTimeFormat)
			}
		case []string:
			if v == nil {
				v = []string{}
			}
			b, _ := json.Marshal(v)
			out[i] = string(b)
		case json.RawMessage:
			if v == nil {
				out[i] = nil
			} else {
				out[i] = string(v)
			}
		case []byte:
			if len(v) > 0 && (v[0] == '{' || v[0] == '[') && utf8.Valid(v) && json.Valid(v) {
				out[i] = string(v)
			} else {
				out[i] = v
			}
		default:
			out[i] = a
		}
	}
	return out
}

var timeLayouts = []string{
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02T15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999Z07:00",
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999",
	"2006-01-02",
}

func parseTime(v any) (time.Time, error) {
	switch t := v.(type) {
	case time.Time:
		return t.UTC(), nil
	case string:
		for _, layout := range timeLayouts {
			if p, err := time.Parse(layout, t); err == nil {
				return p.UTC(), nil
			}
		}
		return time.Time{}, fmt.Errorf("cannot read time %q", t)
	case []byte:
		return parseTime(string(t))
	}
	return time.Time{}, fmt.Errorf("cannot read time from %T", v)
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	case time.Time:
		return t.UTC().Format(sqliteTimeFormat)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// assign stores a raw SQLite value in a destination of the type the store
// functions use (the same types pgx fills for PostgreSQL).
func assign(dest, v any) error {
	switch d := dest.(type) {
	case *any:
		*d = v
	case *string:
		*d = asString(v)
	case **string:
		if v == nil {
			*d = nil
		} else {
			s := asString(v)
			*d = &s
		}
	case *bool:
		switch t := v.(type) {
		case int64:
			*d = t != 0
		case bool:
			*d = t
		case nil:
			*d = false
		default:
			return fmt.Errorf("cannot read bool from %T", v)
		}
	case *int:
		n, err := asInt(v)
		*d = int(n)
		return err
	case *int64:
		n, err := asInt(v)
		*d = n
		return err
	case *float64:
		switch t := v.(type) {
		case float64:
			*d = t
		case int64:
			*d = float64(t)
		}
	case *[]byte:
		if v == nil {
			*d = nil
		} else {
			*d = []byte(asString(v))
		}
	case *json.RawMessage:
		if v == nil {
			*d = nil
		} else {
			*d = json.RawMessage(asString(v))
		}
	case *time.Time:
		if v == nil {
			*d = time.Time{}
			return nil
		}
		t, err := parseTime(v)
		*d = t
		return err
	case **time.Time:
		if v == nil {
			*d = nil
			return nil
		}
		t, err := parseTime(v)
		*d = &t
		return err
	case *[]string:
		if v == nil {
			*d = []string{}
			return nil
		}
		list := []string{}
		if err := json.Unmarshal([]byte(asString(v)), &list); err != nil {
			return err
		}
		*d = list
	default:
		if s, ok := dest.(sql.Scanner); ok {
			return s.Scan(v)
		}
		rv := reflect.ValueOf(dest)
		if rv.Kind() != reflect.Pointer {
			return fmt.Errorf("unsupported destination %T", dest)
		}
		// Named basic types (e.g. authz.SubjectKind, authz.Level).
		switch el := rv.Elem(); el.Kind() {
		case reflect.String:
			el.SetString(asString(v))
			return nil
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			n, err := asInt(v)
			el.SetInt(n)
			return err
		case reflect.Bool:
			n, err := asInt(v)
			el.SetBool(n != 0)
			return err
		}
		// Maps, structs, slices of structs: stored as JSON text.
		if v != nil {
			return json.Unmarshal([]byte(asString(v)), dest)
		}
		return fmt.Errorf("unsupported destination %T", dest)
	}
	return nil
}

func asInt(v any) (int64, error) {
	switch t := v.(type) {
	case int64:
		return t, nil
	case float64:
		return int64(t), nil
	case nil:
		return 0, nil
	case bool:
		if t {
			return 1, nil
		}
		return 0, nil
	}
	return 0, fmt.Errorf("cannot read number from %T", v)
}

// sqliteErr maps SQLite errors to what the store expects from PostgreSQL:
// no rows → pgx.ErrNoRows, unique/primary-key violation → code 23505,
// foreign-key violation → 23503.
func sqliteErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return pgx.ErrNoRows
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() {
		case 2067, 1555: // SQLITE_CONSTRAINT_UNIQUE, SQLITE_CONSTRAINT_PRIMARYKEY
			return &pgconn.PgError{Code: "23505", Message: se.Error()}
		case 787: // SQLITE_CONSTRAINT_FOREIGNKEY
			return &pgconn.PgError{Code: "23503", Message: se.Error()}
		}
	}
	return err
}

var registerOnce sync.Once

// registerSQLiteFunctions adds now() and gen_random_uuid() to SQLite so the
// queries keep PostgreSQL's names. now() returns the stored time format.
func registerSQLiteFunctions() {
	registerOnce.Do(func() {
		sqlite.MustRegisterScalarFunction("now", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
			return time.Now().UTC().Format(sqliteTimeFormat), nil
		})
		sqlite.MustRegisterScalarFunction("gen_random_uuid", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
			return uuid.NewString(), nil
		})
	})
}

// keyedMutex replaces PostgreSQL advisory locks for the bundled database
// (one KubeBound process owns the file).
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func (k *keyedMutex) get(key string) *sync.Mutex {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.locks == nil {
		k.locks = map[string]*sync.Mutex{}
	}
	m, ok := k.locks[key]
	if !ok {
		m = &sync.Mutex{}
		k.locks[key] = m
	}
	return m
}

// sqliteDSN opens the file with WAL (readers don't block the writer), a busy
// timeout, foreign keys on and BEGIN IMMEDIATE for transactions.
func sqliteDSN(path string) string {
	params := []string{
		"_pragma=busy_timeout(10000)",
		"_pragma=journal_mode(WAL)",
		"_pragma=synchronous(NORMAL)",
		"_pragma=foreign_keys(1)",
		"_txlock=immediate",
	}
	return "file:" + path + "?" + strings.Join(params, "&")
}
