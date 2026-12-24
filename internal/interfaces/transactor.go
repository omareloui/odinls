package interfaces

import "context"

// Transactor runs units of work atomically.
type Transactor interface {
	// WithinTx runs fn in a transaction carried by the ctx it gets. A call
	// inside another WithinTx joins it. fn's error rolls back.
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}
