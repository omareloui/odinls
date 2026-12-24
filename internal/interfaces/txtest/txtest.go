// Package txtest has a fake interfaces.Transactor for unit tests.
package txtest

import (
	"context"
	"sync"
)

// Tx is a fake transactor with the real one's semantics minus the
// database: nested calls join the outer one, after-commit work runs when
// the outermost fn succeeds and is dropped when it fails. It counts the
// outermost calls.
type Tx struct {
	mu    sync.Mutex
	calls int
}

type key struct{}

type state struct{ hooks []func() }

// Calls is how many transactions were started (joined calls don't count).
func (t *Tx) Calls() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.calls
}

func (t *Tx) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(key{}).(*state); ok {
		return fn(ctx)
	}
	t.mu.Lock()
	t.calls++
	t.mu.Unlock()

	s := &state{}
	if err := fn(context.WithValue(ctx, key{}, s)); err != nil {
		return err
	}
	for _, h := range s.hooks {
		h()
	}
	return nil
}

func (t *Tx) AfterCommit(ctx context.Context, fn func(ctx context.Context)) {
	s, ok := ctx.Value(key{}).(*state)
	if !ok {
		fn(ctx)
		return
	}
	out := context.WithValue(ctx, key{}, nil)
	s.hooks = append(s.hooks, func() { fn(out) })
}
