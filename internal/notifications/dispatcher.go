// Package notifications emails customers and staff about what happens in
// the store. It subscribes to the application's events, renders the emails
// right away and sends them in the background, retrying failures, so a
// request never fails (or waits) because email did.
package notifications

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

// Config tunes the dispatcher. Zero values get defaults.
type Config struct {
	// AdminEmails get the staff notifications (new orders, proofs,
	// cancellations). None turns those off.
	AdminEmails []string
	// BaseURL is the site's origin for links, used when the store settings
	// have no site URL.
	BaseURL string

	// Workers send in parallel (default 2).
	Workers int
	// QueueSize is how many emails can wait; more are dropped (default
	// 256).
	QueueSize int
	// MaxAttempts is how many times one email is tried (default 4).
	MaxAttempts int
	// Backoff is the wait after the first failure, doubling after each
	// next one (default 2s).
	Backoff time.Duration
}

func (c *Config) defaults() {
	if c.Workers <= 0 {
		c.Workers = 2
	}
	if c.QueueSize <= 0 {
		c.QueueSize = 256
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 4
	}
	if c.Backoff <= 0 {
		c.Backoff = 2 * time.Second
	}
}

// ErrQueueFull is an email dropped because too many are waiting.
var ErrQueueFull = errors.New("notifications: the queue is full")

type job struct {
	event string
	msg   interfaces.Message
	log   *zap.Logger
}

// Dispatcher turns events into emails and sends them on a bounded worker
// pool.
type Dispatcher struct {
	notifier interfaces.Notifier
	settings settings.SettingsService
	cfg      Config

	jobs chan job
	// stop cuts retry waits short on Close.
	stop chan struct{}
	wg   sync.WaitGroup

	mu     sync.RWMutex
	closed bool
}

// New starts a dispatcher. Subscribe its Handle to the application's events
// and Close it on shutdown.
func New(n interfaces.Notifier, s settings.SettingsService, cfg Config) *Dispatcher {
	cfg.defaults()
	d := &Dispatcher{
		notifier: n,
		settings: s,
		cfg:      cfg,
		jobs:     make(chan job, cfg.QueueSize),
		stop:     make(chan struct{}),
	}
	for range cfg.Workers {
		d.wg.Add(1)
		go d.work()
	}
	return d
}

// Handle is an events.Handler: it renders the event's emails and queues
// them.
func (d *Dispatcher) Handle(ctx context.Context, e events.Event) {
	l := logger.FromCtx(ctx).With(zap.String("event", e.EventName()))
	msgs, err := d.messagesFor(ctx, e)
	if err != nil {
		l.Error("rendering the notification emails", zap.Error(err))
		return
	}
	for _, m := range msgs {
		if err := d.enqueue(job{event: e.EventName(), msg: m, log: l}); err != nil {
			l.Error("dropping a notification email", zap.String("subject", m.Subject), zap.Error(err))
		}
	}
}

func (d *Dispatcher) enqueue(j job) error {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.closed {
		return errors.New("notifications: the dispatcher is closed")
	}
	select {
	case d.jobs <- j:
		return nil
	default:
		return ErrQueueFull
	}
}

// Close stops taking emails and waits (until ctx is done) for the queued
// ones to be sent. Pending retries are given up.
func (d *Dispatcher) Close(ctx context.Context) error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	close(d.jobs)
	close(d.stop)
	d.mu.Unlock()

	done := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *Dispatcher) work() {
	defer d.wg.Done()
	for j := range d.jobs {
		d.deliver(j)
	}
}

// deliver sends j, retrying with exponential backoff.
func (d *Dispatcher) deliver(j job) {
	l := j.log.With(zap.Strings("to", j.msg.To), zap.String("subject", j.msg.Subject))
	ctx := logger.WithContext(context.Background(), l)

	wait := d.cfg.Backoff
	for attempt := 1; ; attempt++ {
		err := d.notify(ctx, j.msg)
		if err == nil {
			l.Info("sent a notification email", zap.Int("attempt", attempt))
			return
		}
		if attempt >= d.cfg.MaxAttempts {
			l.Error("giving up on a notification email", zap.Int("attempts", attempt), zap.Error(err))
			return
		}
		l.Warn("sending a notification email failed, retrying", zap.Int("attempt", attempt), zap.Duration("in", wait), zap.Error(err))
		select {
		case <-time.After(wait):
		case <-d.stop:
			l.Error("shutting down: giving up on a notification email", zap.Int("attempts", attempt), zap.Error(err))
			return
		}
		wait *= 2
	}
}

// notify sends m, turning a notifier panic into an error so one bad email
// can't kill a worker.
func (d *Dispatcher) notify(ctx context.Context, m interfaces.Message) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("notifier panicked")
			logger.FromCtx(ctx).Error("notifier panicked", zap.Any("panic", r))
		}
	}()
	return d.notifier.Notify(ctx, m)
}
