package order

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

// ErrPaymentNotApplicable is an online payment the order can't take
// anymore (it was canceled, or that part is already paid). The money has
// to go back to the customer.
var ErrPaymentNotApplicable = errors.New("the order can't take this payment")

// OnlinePayment is a payment that succeeded at a payment provider.
type OnlinePayment struct {
	OrderID   string
	PaymentID string
	// Provider is the provider's name, e.g. PAYMOB.
	Provider string
	Purpose  PaymentPurposeEnum
	Amount   float64
	At       time.Time
}

// roundMoney drops float noise below a piaster.
func roundMoney(v float64) float64 {
	return math.Round(v*100) / 100
}

// PaidOnline is the sum of the amounts paid online.
func (o *Order) PaidOnline() float64 {
	var sum float64
	for _, r := range o.ReceivedAmounts {
		if r.Online() {
			sum += r.Amount
		}
	}
	return roundMoney(sum)
}

// OnlinePayments are the amounts paid online, oldest first.
func (o *Order) OnlinePayments() []ReceivedAmount {
	var out []ReceivedAmount
	for _, r := range o.ReceivedAmounts {
		if r.Online() {
			out = append(out, r)
		}
	}
	return out
}

// RefundedOnline is the sum of the refunds sent back online.
func (o *Order) RefundedOnline() float64 {
	var sum float64
	for _, r := range o.Refunds {
		if r.Method == RefundOnline {
			sum += r.Amount
		}
	}
	return roundMoney(sum)
}

// HasPayment reports whether the order already took the online payment.
func (o *Order) HasPayment(paymentID string) bool {
	return slices.ContainsFunc(o.ReceivedAmounts, func(r ReceivedAmount) bool {
		return r.PaymentID == paymentID
	})
}

// OnlineRefundDue is what a closed order still owes back to the card or
// wallet it was paid online with: everything paid online, less a deposit
// forfeited by the cancel and what was refunded already.
func (o *Order) OnlineRefundDue() float64 {
	if !o.IsClosed() {
		return 0
	}
	var keep float64
	if o.Deposit.Status == DepositForfeited {
		keep = o.Deposit.Amount
	}
	return max(roundMoney(o.PaidOnline()-keep-o.RefundedOnline()), 0)
}

// OnlineAmount is what paying for purpose online costs now, and whether
// the order can be paid that way at all: the deposit while it's awaited,
// or the whole order while nothing was paid yet.
func (o *Order) OnlineAmount(purpose PaymentPurposeEnum) (float64, bool) {
	if o.IsFinished() {
		return 0, false
	}
	switch o.Status {
	case "", StatusPendingConfirmation, StatusConfirmed:
	default:
		return 0, false
	}
	switch purpose {
	case PurposeDeposit:
		if !o.Deposit.Required() || o.Deposit.Status != DepositAwaiting {
			return 0, false
		}
		return roundMoney(o.Deposit.Amount), true
	case PurposeFull:
		if len(o.ReceivedAmounts) > 0 {
			return 0, false
		}
		switch o.Deposit.Status {
		case "", DepositNone, DepositAwaiting:
		default:
			return 0, false
		}
		total := roundMoney(o.TotalPrice())
		return total, total > 0
	}
	return 0, false
}

// OnlinePayable reports whether the customer can pay for purpose online.
func (o *Order) OnlinePayable(purpose PaymentPurposeEnum) bool {
	_, ok := o.OnlineAmount(purpose)
	return ok
}

func (s *orderService) RecordOnlinePayment(ctx context.Context, in *OnlinePayment) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if in == nil || in.PaymentID == "" || in.Amount <= 0 || !in.Purpose.IsValid() {
			return nil, errs.ErrInvalidFloat
		}
		ord, err := s.repo.GetOrderByID(ctx, in.OrderID)
		if err != nil {
			return nil, err
		}
		// A repeated webhook: already recorded.
		if ord.HasPayment(in.PaymentID) {
			return ord, nil
		}
		want, ok := ord.OnlineAmount(in.Purpose)
		if !ok || roundMoney(in.Amount) < want {
			return nil, ErrPaymentNotApplicable
		}

		at := in.At
		if at.IsZero() {
			at = time.Now()
		}
		ord.ReceivedAmounts = append(ord.ReceivedAmounts, ReceivedAmount{
			Amount: roundMoney(in.Amount), Date: at,
			PaymentID: in.PaymentID, Provider: strings.ToUpper(in.Provider),
		})
		if ord.Deposit.Required() {
			ord.Deposit.Status = DepositConfirmed
			ord.Deposit.RejectionNote = ""
		}
		if in.Purpose == PurposeFull {
			ord.PaymentMethod = PaymentOnline
		}
		if ord.Status == StatusPendingConfirmation || ord.Status == "" {
			ord.setStatus(StatusConfirmed, "", "Paid online", at)
		}

		updated, err := s.repo.UpdateOrderByID(ctx, ord.ID, ord, WithPopulatedClient)
		if err != nil {
			return nil, err
		}
		s.publish(ctx, PaidOnline{Order: updated, Amount: roundMoney(in.Amount), Purpose: in.Purpose})
		return updated, nil
	})
}

func (s *orderService) RecordOnlineRefund(ctx context.Context, orderID string, rf *Refund) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if rf == nil || rf.Amount <= 0 || rf.PaymentID == "" || rf.ProviderRef == "" {
			return nil, errs.ErrInvalidFloat
		}
		ord, err := s.repo.GetOrderByID(ctx, orderID)
		if err != nil {
			return nil, err
		}
		// Recorded already (a retry after the order save failed).
		if slices.ContainsFunc(ord.Refunds, func(r Refund) bool {
			return r.Method == RefundOnline && r.ProviderRef == rf.ProviderRef
		}) {
			return ord, nil
		}

		refund := *rf
		refund.Method = RefundOnline
		refund.Amount = roundMoney(refund.Amount)
		refund.ByUserID = ""
		if refund.Date.IsZero() {
			refund.Date = time.Now()
		}
		ord.Refunds = append(ord.Refunds, refund)
		if ord.Deposit.Status == DepositRefundPending && ord.OnlineRefundDue() == 0 {
			ord.Deposit.Status = DepositRefunded
		}

		updated, err := s.repo.UpdateOrderByID(ctx, ord.ID, ord, WithPopulatedClient)
		if err != nil {
			return nil, err
		}
		s.publish(ctx, RefundRecorded{Order: updated, Refund: refund})
		return updated, nil
	})
}

// GetOrderForPayment reads an order for the payment flows (webhooks,
// refunds), with no claims: never hand it ids from request input.
func (s *orderService) GetOrderForPayment(ctx context.Context, id string) (*Order, error) {
	return s.repo.GetOrderByID(ctx, id)
}

// keepOnlinePayments puts the online payments of curr back on an edited
// order: the edit form only carries amounts staff recorded by hand.
func keepOnlinePayments(curr, edited *Order) {
	manual := make([]ReceivedAmount, 0, len(edited.ReceivedAmounts))
	for _, r := range edited.ReceivedAmounts {
		if !r.Online() {
			manual = append(manual, r)
		}
	}
	edited.ReceivedAmounts = append(curr.OnlinePayments(), manual...)
}
