package views

import (
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
)

// OnlinePay is how customers can pay online (no providers: online payments
// are off).
type OnlinePay struct {
	Providers []payment.ProviderEnum
	// Sandbox shows a test mode note.
	Sandbox bool
}

func (p OnlinePay) Enabled() bool {
	return len(p.Providers) > 0
}

// Offers reports whether the order can be paid online now.
func (p OnlinePay) Offers(o *order.Order) bool {
	return p.Enabled() && (o.OnlinePayable(order.PurposeDeposit) || o.OnlinePayable(order.PurposeFull))
}

// AccountOrderView is the customer's order page's context.
type AccountOrderView struct {
	// JustPlaced thanks the customer for the order.
	JustPlaced bool
	// PaymentNotice is "canceled" (the customer backed out of a payment) or
	// "failed" (the payment couldn't start).
	PaymentNotice string
	Pay           OnlinePay
}

// onlineRefundText says what goes back to the customer's card or wallet,
// if anything.
func onlineRefundText(o *order.Order) string {
	due := o.OnlineRefundDue()
	if due <= 0 {
		return ""
	}
	return formatEGP(due) + " is being refunded to the card or wallet you paid with. It can take a few days to show up."
}

// cancelOnlineRefund is what canceling now would send back online.
func cancelOnlineRefund(o *order.Order) float64 {
	paid := o.PaidOnline()
	if paid <= 0 {
		return 0
	}
	if o.CancelDepositOutcome() == order.DepositForfeited {
		return max(paid-o.Deposit.Amount, 0)
	}
	return paid
}
