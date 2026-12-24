// Package events lets services announce what happened (an order was placed,
// a password reset was asked for) without knowing who reacts to it, e.g.
// email notifications.
package events

import (
	"context"
	"sync"

	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

// Event is something that happened in the domain. Events are published
// after the change is saved.
type Event interface {
	EventName() string
}

// Publisher hands events to their subscribers. Publish never fails the
// caller: subscribers deal with their own errors.
type Publisher interface {
	Publish(ctx context.Context, e Event)
}

// Handler reacts to a published event. It runs on the publisher's goroutine,
// so slow work (e.g. sending email) belongs on a queue.
type Handler func(ctx context.Context, e Event)

// Bus is a synchronous, in-process Publisher that fans events out to its
// subscribers. Subscribe before serving requests.
type Bus struct {
	mu       sync.RWMutex
	handlers []Handler
}

func NewBus() *Bus {
	return &Bus{}
}

// Subscribe adds a handler for every event.
func (b *Bus) Subscribe(h Handler) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers = append(b.handlers, h)
}

func (b *Bus) Publish(ctx context.Context, e Event) {
	if b == nil || e == nil {
		return
	}
	b.mu.RLock()
	handlers := b.handlers
	b.mu.RUnlock()
	for _, h := range handlers {
		b.call(ctx, h, e)
	}
}

// call runs h, so a panicking subscriber can't fail the request that
// published the event.
func (b *Bus) call(ctx context.Context, h Handler, e Event) {
	defer func() {
		if r := recover(); r != nil {
			logger.FromCtx(ctx).Error("event handler panicked",
				zap.String("event", e.EventName()), zap.Any("panic", r))
		}
	}()
	h(ctx, e)
}

// Nop drops every event.
type Nop struct{}

func (Nop) Publish(context.Context, Event) {}

// OrNop returns p, or Nop when p is nil.
func OrNop(p Publisher) Publisher {
	if p == nil {
		return Nop{}
	}
	return p
}

// Recorder keeps published events, for tests.
type Recorder struct {
	mu     sync.Mutex
	events []Event
}

func (r *Recorder) Publish(_ context.Context, e Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

// Events returns the events published so far.
func (r *Recorder) Events() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.events...)
}

// TxDeferrer queues work until the transaction in ctx commits
// (interfaces.Transactor has it).
type TxDeferrer interface {
	AfterCommit(ctx context.Context, fn func(ctx context.Context))
}

// AfterCommit wraps pub so that events published inside a transaction are
// handed over once it commits, and dropped if it rolls back. Outside one,
// they go out right away.
func AfterCommit(pub Publisher, tx TxDeferrer) Publisher {
	return afterCommit{pub: OrNop(pub), tx: tx}
}

type afterCommit struct {
	pub Publisher
	tx  TxDeferrer
}

func (a afterCommit) Publish(ctx context.Context, e Event) {
	if e == nil {
		return
	}
	a.tx.AfterCommit(ctx, func(ctx context.Context) { a.pub.Publish(ctx, e) })
}
