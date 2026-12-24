package events_test

import (
	"context"
	"testing"

	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/stretchr/testify/assert"
)

type ping struct{}

func (ping) EventName() string { return "ping" }

func TestBusFansOutAndSurvivesPanics(t *testing.T) {
	bus := events.NewBus()
	var got []string
	bus.Subscribe(func(context.Context, events.Event) { panic("boom") })
	bus.Subscribe(func(_ context.Context, e events.Event) { got = append(got, e.EventName()) })

	assert.NotPanics(t, func() { bus.Publish(context.Background(), ping{}) })
	assert.Equal(t, []string{"ping"}, got)
}

func TestOrNop(t *testing.T) {
	assert.IsType(t, events.Nop{}, events.OrNop(nil))
	r := &events.Recorder{}
	events.OrNop(r).Publish(context.Background(), ping{})
	assert.Len(t, r.Events(), 1)
}
