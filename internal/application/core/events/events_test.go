package events_test

import (
	"context"
	"testing"

	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/interfaces/txtest"
	"github.com/stretchr/testify/assert"
)

type ping struct{}

func (ping) EventName() string { return "ping" }

func TestBusFansOutAndSurvivesPanics(t *testing.T) {
	bus := events.NewBus()
	var got []string
	bus.Subscribe(func(context.Context, events.Event) { panic("boom") })
	bus.Subscribe(func(_ context.Context, e events.Event) { got = append(got, e.EventName()) })

	assert.NotPanics(t, func() { bus.Publish(t.Context(), ping{}) })
	assert.Equal(t, []string{"ping"}, got)
}

func TestOrNop(t *testing.T) {
	assert.IsType(t, events.Nop{}, events.OrNop(nil))
	r := &events.Recorder{}
	events.OrNop(r).Publish(t.Context(), ping{})
	assert.Len(t, r.Events(), 1)
}

func TestAfterCommit(t *testing.T) {
	tx := &txtest.Tx{}
	r := &events.Recorder{}
	pub := events.AfterCommit(r, tx)

	pub.Publish(t.Context(), ping{})
	assert.Len(t, r.Events(), 1, "no tx: published now")

	_ = tx.WithinTx(t.Context(), func(ctx context.Context) error {
		pub.Publish(ctx, ping{})
		assert.Len(t, r.Events(), 1, "held until commit")
		return nil
	})
	assert.Len(t, r.Events(), 2, "published on commit")

	_ = tx.WithinTx(t.Context(), func(ctx context.Context) error {
		pub.Publish(ctx, ping{})
		return assert.AnError
	})
	assert.Len(t, r.Events(), 2, "dropped on rollback")
}
