package customrequest

import (
	"context"

	"github.com/omareloui/odinls/internal/application/core/events"
)

// Custom request events, published after the change is saved. Subscribers
// get the saved request and must not change it.

// Submitted is a new request.
type Submitted struct{ Request *CustomRequest }

// Quoted is a quote sent (or re-sent) to the customer.
type Quoted struct{ Request *CustomRequest }

// MessagePosted is a new thread message (Message.FromStaff says by whom).
type MessagePosted struct {
	Request *CustomRequest
	Message Message
}

// Closed is a request declined or canceled (Request.Status and ClosedBy
// say how and by whom).
type Closed struct{ Request *CustomRequest }

// Accepted is a quote the customer accepted; Request.OrderRef is its
// order (which publishes order.Placed itself).
type Accepted struct{ Request *CustomRequest }

func (Submitted) EventName() string     { return "customrequest.submitted" }
func (Quoted) EventName() string        { return "customrequest.quoted" }
func (MessagePosted) EventName() string { return "customrequest.message_posted" }
func (Closed) EventName() string        { return "customrequest.closed" }
func (Accepted) EventName() string      { return "customrequest.accepted" }

func (s *service) publish(ctx context.Context, e events.Event) {
	s.events.Publish(ctx, e)
}
