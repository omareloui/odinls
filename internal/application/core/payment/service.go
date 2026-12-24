package payment

import (
	"context"
	"net/http"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
)

type PaymentService interface {
	// Providers are the online providers customers can pay with, in display
	// order (none when online payments are off).
	Providers(ctx context.Context) []ProviderEnum
	// Sandbox reports whether the providers run in test mode.
	Sandbox(ctx context.Context) bool

	// StartMyPayment starts paying the customer's order online, for its
	// deposit or in full, and returns the payment, whose RedirectURL is the
	// provider's payment page. A pending payment of the same kind started
	// a moment ago is reused.
	StartMyPayment(ctx context.Context, claims *jwtadapter.AccessClaims, orderRef string, provider ProviderEnum, purpose order.PaymentPurposeEnum) (*Payment, error)
	// GetMyPayment returns a payment of the customer's order (others' are
	// errs.ErrDocumentNotFound).
	GetMyPayment(ctx context.Context, claims *jwtadapter.AccessClaims, orderRef, paymentID string) (*Payment, error)

	// HandleWebhook verifies and applies a provider's webhook. It's public:
	// the provider's signature is the authorization, and repeated webhooks
	// are no-ops. interfaces.ErrInvalidSignature means it was rejected.
	HandleWebhook(ctx context.Context, provider ProviderEnum, r *http.Request) error

	// GetOrderPayments lists an order's payments, newest first. Staff only.
	GetOrderPayments(ctx context.Context, claims *jwtadapter.AccessClaims, orderID string) ([]Payment, error)
	// RefundOrder sends back what a closed order owes to the cards and
	// wallets it was paid online with (see order.Order.OnlineRefundDue).
	// Admins and craftsmen.
	RefundOrder(ctx context.Context, claims *jwtadapter.AccessClaims, orderID string) (*order.Order, error)

	// HandleEvent reacts to order events: canceled orders paid online are
	// refunded, and deposits staff confirm by hand are recorded as manual
	// payments. Subscribe it to the application's events.
	HandleEvent(ctx context.Context, e events.Event)
}
