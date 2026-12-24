package payment

import (
	"net/url"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/application/core/order"
)

// Currency is the only currency the store charges in.
const Currency = "EGP"

// Payment is one attempt to pay (part of) an order, online or recorded by
// staff.
type Payment struct {
	ID       string `json:"id"`
	OrderID  string `json:"order_id"`
	OrderRef string `json:"order_ref"`

	Provider ProviderEnum             `json:"provider"`
	Purpose  order.PaymentPurposeEnum `json:"purpose"`
	Amount   float64                  `json:"amount"`
	Currency string                   `json:"currency"`
	Status   StatusEnum               `json:"status"`

	// ProviderRef is the provider's payment (transaction) id, unique per
	// provider; set once the payment succeeds.
	ProviderRef string `json:"provider_ref,omitzero"`
	// SessionRef is the provider's checkout id (see
	// interfaces.CheckoutSession).
	SessionRef string `json:"session_ref,omitzero"`
	// RedirectURL is the provider's payment page, reused while the payment
	// is pending.
	RedirectURL string `json:"-"`

	FailureReason string `json:"failure_reason,omitzero"`

	RefundedAmount float64  `json:"refunded_amount,omitzero"`
	Refunds        []Refund `json:"refunds,omitzero"`

	// Raw is the last webhook body, as the provider sent it.
	Raw string `json:"-"`

	PaidAt    time.Time `json:"paid_at,omitzero"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Refund is money sent back through the payment's provider.
type Refund struct {
	Amount      float64   `json:"amount"`
	ProviderRef string    `json:"provider_ref"`
	At          time.Time `json:"at"`
}

// Refundable is what can still be sent back.
func (p *Payment) Refundable() float64 {
	if p.Status != StatusSucceeded && p.Status != StatusRefunded {
		return 0
	}
	return max(roundMoney(p.Amount-p.RefundedAmount), 0)
}

// IsFinal reports whether the payment won't change anymore (besides
// refunds).
func (p *Payment) IsFinal() bool {
	return p.Status != StatusPending
}

// ReturnPath is where the customer lands back from the provider: a page
// that waits for the provider's webhook.
func ReturnPath(orderRef, paymentID string) string {
	return "/account/orders/" + url.PathEscape(orderRef) + "/payments/" + url.PathEscape(paymentID)
}

// CancelPath is where the customer lands after backing out of a payment.
func CancelPath(orderRef string) string {
	return "/account/orders/" + url.PathEscape(orderRef) + "?payment=canceled"
}

// WebhookPath is where provider posts its webhooks.
func WebhookPath(p ProviderEnum) string {
	return "/webhooks/" + strings.ToLower(string(p))
}
