// Package sqldb is the engine-agnostic SQL layer the domain repositories talk
// to. Engine specifics (bind style, error codes, locking, search) live behind
// Dialect, so adding an engine is a new dialect plus migrations.
package sqldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
)

// Querier is what repositories run statements on: the pool or the current
// transaction (*sqlx.DB and *sqlx.Tx both satisfy it).
type Querier interface {
	sqlx.ExtContext
	GetContext(ctx context.Context, dest any, q string, args ...any) error
	SelectContext(ctx context.Context, dest any, q string, args ...any) error
}

// Dialect holds what differs between engines.
type Dialect interface {
	Name() string
	// BindType is the placeholder style (sqlx.QUESTION, sqlx.DOLLAR, ...).
	// Queries are written with `?` and rebound to it.
	BindType() int
	// MapError turns engine errors into domain ones: unique violation →
	// errs.ErrDocumentAlreadyExists, foreign key → errs.ErrInvalidID, no rows
	// → errs.ErrDocumentNotFound. Anything else is returned as is.
	MapError(err error) error
	// Retryable reports whether a transaction failed on a lock/serialization
	// conflict and can be run again from the start.
	Retryable(err error) bool
	// ForUpdate is the row-lock suffix for a SELECT inside a transaction
	// ("" where transactions already serialize writers).
	ForUpdate() string
	// ProductSearch returns the join, condition and order expression that
	// full-text search products for q, and the args of the condition.
	ProductSearch(q string) (join, where, order string, args []any)
}

// MaxTxAttempts is how many times WithinTx runs fn when it keeps failing on a
// retryable error.
const MaxTxAttempts = 3

// DB is the pool plus its dialect. It implements interfaces.Transactor.
type DB struct {
	pool    *sqlx.DB
	dialect Dialect
	timeout time.Duration
}

// New wraps an open pool. timeout bounds each statement run outside a
// transaction and each whole transaction (0 = no limit).
func New(pool *sqlx.DB, dialect Dialect, timeout time.Duration) *DB {
	return &DB{pool: pool, dialect: dialect, timeout: timeout}
}

func (d *DB) Dialect() Dialect { return d.dialect }

// Pool returns the underlying pool, e.g. for migrations.
func (d *DB) Pool() *sqlx.DB { return d.pool }

func (d *DB) Close() error { return d.pool.Close() }

// Rebind rewrites `?` placeholders to the dialect's style.
func (d *DB) Rebind(q string) string { return sqlx.Rebind(d.dialect.BindType(), q) }

type txKey struct{}

type txState struct {
	db *DB
	tx *sqlx.Tx
	// parent is the ctx WithinTx got: no transaction, no tx deadline.
	parent context.Context
	hooks  []func()
}

func txFrom(ctx context.Context, d *DB) *txState {
	s, _ := ctx.Value(txKey{}).(*txState)
	if s == nil || s.db != d {
		return nil
	}
	return s
}

// InTx reports whether ctx carries a transaction of this DB.
func (d *DB) InTx(ctx context.Context) bool { return txFrom(ctx, d) != nil }

// Q returns the transaction carried by ctx, else the pool.
func (d *DB) Q(ctx context.Context) Querier {
	if s := txFrom(ctx, d); s != nil {
		return s.tx
	}
	return d.pool
}

// withTimeout bounds a statement run outside a transaction. Inside one, the
// transaction's own deadline applies.
func (d *DB) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if d.timeout <= 0 || d.InTx(ctx) {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d.timeout)
}

// WithinTx runs fn in a transaction carried by the ctx fn gets. When ctx
// already carries one, fn joins it. fn's error (or panic, which is
// re-raised) rolls back; success commits and then runs the AfterCommit hooks
// in order. The whole fn is run again, up to MaxTxAttempts times, when it
// fails on an error the dialect calls retryable.
func (d *DB) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if d.InTx(ctx) {
		return fn(ctx)
	}

	var err error
	for attempt := 1; attempt <= MaxTxAttempts; attempt++ {
		err = d.runTx(ctx, fn)
		if err == nil || !d.dialect.Retryable(err) || ctx.Err() != nil {
			return err
		}
		if attempt < MaxTxAttempts {
			select {
			case <-ctx.Done():
				return err
			case <-time.After(time.Duration(attempt) * 10 * time.Millisecond):
			}
		}
	}
	return err
}

func (d *DB) runTx(parent context.Context, fn func(ctx context.Context) error) (err error) {
	ctx, cancel := parent, context.CancelFunc(func() {})
	if d.timeout > 0 {
		ctx, cancel = context.WithTimeout(parent, d.timeout)
	}
	defer cancel()

	tx, err := d.pool.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	state := &txState{db: d, tx: tx, parent: parent}

	committed := false
	defer func() {
		if committed {
			return
		}
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
	}()

	if err = fn(context.WithValue(ctx, txKey{}, state)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	committed = true

	for _, h := range state.hooks {
		h()
	}
	return nil
}

// AfterCommit queues fn to run once the transaction of d carried by ctx
// commits; it's dropped on rollback. With no such transaction, fn runs now.
// fn gets the ctx the transaction was started from, so it can start its
// own.
func (d *DB) AfterCommit(ctx context.Context, fn func(ctx context.Context)) {
	if s := txFrom(ctx, d); s != nil {
		s.hooks = append(s.hooks, func() { fn(s.parent) })
		return
	}
	fn(ctx)
}

// AfterCommit queues fn to run once the transaction carried by ctx commits;
// it's dropped on rollback. With no transaction in ctx, fn runs now.
func AfterCommit(ctx context.Context, fn func()) {
	if s, _ := ctx.Value(txKey{}).(*txState); s != nil {
		s.hooks = append(s.hooks, fn)
		return
	}
	fn()
}
