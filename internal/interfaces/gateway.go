package interfaces

import (
	"context"
	"errors"
	"net/http"
)

// ErrInvalidSignature is a webhook whose signature doesn't match: it didn't
// come from the provider, or it was changed on the way.
var ErrInvalidSignature = errors.New("invalid webhook signature")

// PaymentGateway is an online payment provider (Paymob, Fawry, Stripe):
// hosted checkout pages, signed webhooks and refunds. Amounts are in minor
// units (piasters).
type PaymentGateway interface {
	// CreateCheckout starts a hosted payment and returns where to send the
	// customer.
	CreateCheckout(ctx context.Context, req CheckoutRequest) (*CheckoutSession, error)
	// VerifyWebhook checks a webhook's signature and reads it. It returns
	// ErrInvalidSignature for anything the provider didn't sign. It reads
	// r.Body.
	VerifyWebhook(r *http.Request) (*GatewayEvent, error)
	// Refund sends amount of a succeeded payment back to the customer.
	Refund(ctx context.Context, req RefundRequest) (*RefundResult, error)
}

// CheckoutRequest is a payment to collect.
type CheckoutRequest struct {
	// MerchantRef is our payment id; webhooks carry it back.
	MerchantRef string
	AmountCents int64
	// Currency is the ISO code, e.g. EGP.
	Currency    string
	Description string
	Customer    CheckoutCustomer
	// ReturnURL is where the customer lands after paying, CancelURL where
	// they land if they back out (providers without one use ReturnURL).
	ReturnURL string
	CancelURL string
	// WebhookURL is where the provider posts the result (providers
	// configured with a fixed webhook ignore it).
	WebhookURL string
}

// CheckoutCustomer is who pays, for the provider's billing data.
type CheckoutCustomer struct {
	FirstName string
	LastName  string
	Email     string
	Phone     string
	City      string
	Street    string
	State     string
}

// CheckoutSession is a started hosted payment.
type CheckoutSession struct {
	// RedirectURL is the provider's payment page.
	RedirectURL string
	// SessionRef is the provider's id of this checkout, echoed by its
	// webhooks (empty when the provider has none). Webhooks with another
	// session are not for this payment.
	SessionRef string
}

// GatewayEventStatus is what a webhook says happened.
type GatewayEventStatus string

const (
	GatewaySucceeded GatewayEventStatus = "SUCCEEDED"
	GatewayFailed    GatewayEventStatus = "FAILED"
	GatewayPending   GatewayEventStatus = "PENDING"
	// GatewayIgnored is a genuine webhook that isn't about a payment's
	// result (refund notices, saved cards, ...).
	GatewayIgnored GatewayEventStatus = "IGNORED"
)

// GatewayEvent is a verified webhook.
type GatewayEvent struct {
	Status GatewayEventStatus
	// MerchantRef is the CheckoutRequest.MerchantRef it's about.
	MerchantRef string
	// ProviderRef is the provider's payment (transaction) id, used for
	// refunds and unique per provider.
	ProviderRef string
	// SessionRef is the checkout it belongs to (see CheckoutSession).
	SessionRef  string
	AmountCents int64
	Currency    string
	// FailureReason says why a payment failed, when the provider tells.
	FailureReason string
	// Raw is the webhook body.
	Raw []byte
}

// RefundRequest is money to send back.
type RefundRequest struct {
	// ProviderRef is the GatewayEvent.ProviderRef of the payment.
	ProviderRef string
	AmountCents int64
	Currency    string
	Reason      string
	// IdempotencyKey makes retrying the same refund safe at providers that
	// support it.
	IdempotencyKey string
}

// RefundResult is a refund the provider accepted.
type RefundResult struct {
	// ProviderRef is the provider's id of the refund.
	ProviderRef string
}
