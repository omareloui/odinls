package interfaces

import "context"

// Transactor runs units of work atomically.
type Transactor interface {
	// WithinTx runs fn in a transaction carried by the ctx it gets. A call
	// inside another WithinTx joins it. fn's error rolls back.
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
	// AfterCommit runs fn once the transaction carried by ctx commits, and
	// drops it on rollback. With no transaction in ctx, fn runs now. The
	// ctx fn gets carries no transaction, so fn can start its own.
	AfterCommit(ctx context.Context, fn func(ctx context.Context))
}

// InTx is tx.WithinTx for a unit of work that returns a value.
func InTx[T any](ctx context.Context, tx Transactor, fn func(ctx context.Context) (T, error)) (T, error) {
	var out T
	err := tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		out, err = fn(ctx)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// NoTx is a Transactor without transactions: fn runs as is, and
// after-commit work runs right away.
type NoTx struct{}

func (NoTx) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (NoTx) AfterCommit(ctx context.Context, fn func(ctx context.Context)) { fn(ctx) }

// OrNoTx returns tx, or NoTx when tx is nil.
func OrNoTx(tx Transactor) Transactor {
	if tx == nil {
		return NoTx{}
	}
	return tx
}
