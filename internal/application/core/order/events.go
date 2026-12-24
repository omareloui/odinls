package order

import (
	"context"

	"github.com/omareloui/odinls/internal/application/core/events"
)

// Order events, published after the change is saved. Subscribers get the
// saved order and must not change it.

// Placed is a new storefront order.
type Placed struct{ Order *Order }

// ProofUploaded is a deposit transfer proof the customer uploaded.
type ProofUploaded struct{ Order *Order }

// DepositReceived is a deposit staff received (the order may have moved to
// confirmed with it).
type DepositReceived struct{ Order *Order }

// DepositRejected is a proof staff couldn't match to a transfer; the
// order's Deposit.RejectionNote says why.
type DepositRejected struct{ Order *Order }

// StatusChanged is a status change other than a cancel.
type StatusChanged struct {
	Order *Order
	From  StatusEnum
}

// Canceled is a canceled order. Order.CanceledBy says by whom and
// Order.Deposit.Status what happened to the deposit.
type Canceled struct{ Order *Order }

// RefundRecorded is a deposit refund staff paid back.
type RefundRecorded struct {
	Order  *Order
	Refund Refund
}

// PaidOnline is a payment that went through online: the deposit or the
// whole order (the order may have moved to confirmed with it).
type PaidOnline struct {
	Order   *Order
	Amount  float64
	Purpose PaymentPurposeEnum
}

func (PaidOnline) EventName() string      { return "order.paid_online" }
func (Placed) EventName() string          { return "order.placed" }
func (ProofUploaded) EventName() string   { return "order.proof_uploaded" }
func (DepositReceived) EventName() string { return "order.deposit_received" }
func (DepositRejected) EventName() string { return "order.deposit_rejected" }
func (StatusChanged) EventName() string   { return "order.status_changed" }
func (Canceled) EventName() string        { return "order.canceled" }
func (RefundRecorded) EventName() string  { return "order.refund_recorded" }

func (s *orderService) publish(ctx context.Context, e events.Event) {
	s.events.Publish(ctx, e)
}

// publishStatusChange announces the move of ord from status from, if it
// moved.
func (s *orderService) publishStatusChange(ctx context.Context, ord *Order, from StatusEnum) {
	switch {
	case ord.Status == from:
	case ord.Status == StatusCanceled:
		s.publish(ctx, Canceled{Order: ord})
	default:
		s.publish(ctx, StatusChanged{Order: ord, From: from})
	}
}
