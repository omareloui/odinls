// Package sqlite is the SQLite dialect of sqldb, on the cgo-free
// modernc.org/sqlite driver.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/pressly/goose/v3"
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/repositories/sql/migrations"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

const driverName = "sqlite"

// MaxOpenConns: WAL lets readers run alongside the one writer, and
// `BEGIN IMMEDIATE` serializes writers.
const MaxOpenConns = 8

func init() {
	sqlx.BindDriver(driverName, sqlx.QUESTION)
}

// Dialect implements sqldb.Dialect for SQLite.
type Dialect struct{}

var _ sqldb.Dialect = Dialect{}

func (Dialect) Name() string      { return "sqlite" }
func (Dialect) BindType() int     { return sqlx.QUESTION }
func (Dialect) ForUpdate() string { return "" } // transactions start with BEGIN IMMEDIATE

func code(err error) (int, bool) {
	var se *sqlite.Error
	if errors.As(err, &se) {
		return se.Code(), true
	}
	return 0, false
}

func (Dialect) MapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return errs.ErrDocumentNotFound
	}
	c, ok := code(err)
	if !ok {
		return err
	}
	switch c {
	case sqlite3.SQLITE_CONSTRAINT_UNIQUE, sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY:
		return fmt.Errorf("%w: %v", errs.ErrDocumentAlreadyExists, err)
	case sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
		return fmt.Errorf("%w: %v", errs.ErrInvalidID, err)
	}
	return err
}

func (Dialect) Retryable(err error) bool {
	c, ok := code(err)
	if !ok {
		return false
	}
	switch c & 0xff { // primary code, without the extended bits
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
		return true
	}
	return false
}

// ProductSearch matches every word of q as a prefix, ranked by bm25.
func (Dialect) ProductSearch(q string) (join, where, order string, args []any) {
	return " JOIN products_fts ON products_fts.product_id = products.id",
		"products_fts MATCH ?",
		"bm25(products_fts)",
		[]any{matchQuery(q)}
}

// matchQuery turns free text into an FTS5 query: each word quoted (so FTS
// syntax in it is literal) and prefix-matched, all of them required.
func matchQuery(q string) string {
	words := strings.Fields(q)
	terms := make([]string, 0, len(words))
	for _, w := range words {
		terms = append(terms, `"`+strings.ReplaceAll(w, `"`, `""`)+`"*`)
	}
	if len(terms) == 0 {
		return `""`
	}
	return strings.Join(terms, " ")
}

// DSN builds the connection string for a database file (or ":memory:") with
// the pragmas the app relies on: WAL, a 5s busy timeout, foreign keys,
// NORMAL sync and immediate transactions.
func DSN(path string) string {
	q := url.Values{}
	for _, p := range []string{
		"journal_mode(WAL)",
		"busy_timeout(5000)",
		"foreign_keys(ON)",
		"synchronous(NORMAL)",
	} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	return "file:" + path + "?" + q.Encode()
}

// Open opens the database at path (a file, or ":memory:" for a private
// in-memory one on a single connection), and applies the migrations.
// timeout bounds each statement and transaction (0 = no limit).
func Open(ctx context.Context, path string, timeout time.Duration) (*sqldb.DB, error) {
	pool, err := sqlx.Open(driverName, DSN(path))
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if path == ":memory:" {
		// Every connection to :memory: is a separate database.
		pool.SetMaxOpenConns(1)
	} else {
		pool.SetMaxOpenConns(MaxOpenConns)
		pool.SetMaxIdleConns(MaxOpenConns)
	}
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if err := Migrate(ctx, pool.DB); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return sqldb.New(pool, Dialect{}, timeout), nil
}

// Migrate applies the pending migrations of migrations/sqlite.
func Migrate(ctx context.Context, db *sql.DB) error {
	p, err := goose.NewProvider(goose.DialectSQLite3, db, migrations.SQLite())
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}
