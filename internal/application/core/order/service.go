package order

import (
	"context"
	"io"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
)

type OrderService interface {
	GetOrders(ctx context.Context, claims *jwtadapter.AccessClaims, opts ...RetrieveOptsFunc) ([]Order, error)
	GetOrderByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Order, error)
	CreateOrder(ctx context.Context, claims *jwtadapter.AccessClaims, ord *Order, opts ...RetrieveOptsFunc) (*Order, error)
	UpdateOrderByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, ord *Order, opts ...RetrieveOptsFunc) (*Order, error)

	// Storefront: the signed-in customer's own orders.

	// PlaceStorefrontOrder orders the customer's cart: it re-checks every
	// line against the catalog, prices shipping, takes in-stock units,
	// saves the order and clears the cart. Submitting the same input.Token
	// again returns the order already placed.
	PlaceStorefrontOrder(ctx context.Context, claims *jwtadapter.AccessClaims, input *CheckoutInput) (*Order, error)
	// PlaceCustomOrder orders an accepted custom request's quote: one
	// custom piece at the quoted price and deposit, shipped as the
	// customer chose. Placing again with the same in.Checkout.Token
	// returns the order already placed.
	PlaceCustomOrder(ctx context.Context, claims *jwtadapter.AccessClaims, in *CustomOrderInput) (*Order, error)
	// GetMyOrders lists the customer's orders, newest first.
	GetMyOrders(ctx context.Context, claims *jwtadapter.AccessClaims) ([]Order, error)
	// GetMyOrderByRef returns one of the customer's orders; others' orders
	// are errs.ErrDocumentNotFound.
	GetMyOrderByRef(ctx context.Context, claims *jwtadapter.AccessClaims, ref string) (*Order, error)
	// AddPaymentProof stores a deposit transfer proof (image or PDF) on the
	// customer's order and marks the deposit as proof submitted.
	AddPaymentProof(ctx context.Context, claims *jwtadapter.AccessClaims, ref string, r io.Reader, note string) (*Order, error)
	// OpenMyPaymentProof opens a proof of the customer's order. The caller
	// closes the reader.
	OpenMyPaymentProof(ctx context.Context, claims *jwtadapter.AccessClaims, ref, proofID string) (io.ReadCloser, *Proof, error)

	// Staff deposit handling.

	// OpenPaymentProof opens any order's proof. Staff only.
	OpenPaymentProof(ctx context.Context, claims *jwtadapter.AccessClaims, id, proofID string) (io.ReadCloser, *Proof, error)
	// ConfirmDeposit records the deposit as received and confirms a pending
	// order.
	ConfirmDeposit(ctx context.Context, claims *jwtadapter.AccessClaims, id string) (*Order, error)
	// RejectDepositProof sends the deposit back to awaiting, with a note
	// for the customer.
	RejectDepositProof(ctx context.Context, claims *jwtadapter.AccessClaims, id, note string) (*Order, error)
	// SetDepositPercent overrides the deposit as a percent of the subtotal
	// (0 drops it), while it isn't confirmed yet.
	SetDepositPercent(ctx context.Context, claims *jwtadapter.AccessClaims, id string, percent float64) (*Order, error)

	// Cancellation and refunds.

	// CancelMyOrder cancels the customer's order while no piece went past
	// design (see Order.CustomerCanCancel). A paid deposit goes to refund
	// pending, or forfeited once materials are committed; held stock goes
	// back.
	CancelMyOrder(ctx context.Context, claims *jwtadapter.AccessClaims, ref, reason string) (*Order, error)
	// CancelOrder is the staff cancel, with the same deposit and stock
	// rules, for any order not finished yet.
	CancelOrder(ctx context.Context, claims *jwtadapter.AccessClaims, id, reason string) (*Order, error)
	// RecordRefund records the refund of a refund-pending deposit.
	RecordRefund(ctx context.Context, claims *jwtadapter.AccessClaims, id string, refund *Refund) (*Order, error)
	// SetMaterialsCommitted sets (now) or clears the order's materials
	// commitment by hand.
	SetMaterialsCommitted(ctx context.Context, claims *jwtadapter.AccessClaims, id string, committed bool) (*Order, error)

	// Online payments. System-level (no claims): the payment service calls
	// them for payments and refunds a provider confirmed.

	// RecordOnlinePayment adds a payment that succeeded online to the order:
	// it confirms the deposit (and a pending order) and, for a full
	// payment, marks the order paid online. A payment already recorded is a
	// no-op; ErrPaymentNotApplicable means the order can't take it (closed,
	// or already paid) and the money should go back.
	RecordOnlinePayment(ctx context.Context, in *OnlinePayment) (*Order, error)
	// RecordOnlineRefund adds a refund sent back through the provider
	// (idempotent on refund.ProviderRef). It settles a refund-pending
	// deposit once nothing is due anymore.
	RecordOnlineRefund(ctx context.Context, orderID string, refund *Refund) (*Order, error)
	// GetOrderForPayment reads an order by id for the payment flows. Never
	// pass it ids from request input.
	GetOrderForPayment(ctx context.Context, id string) (*Order, error)

	// Workshop.

	// UpdateItemProgress moves an item along. Admins can update any item,
	// craftsmen only the items assigned to them.
	UpdateItemProgress(ctx context.Context, claims *jwtadapter.AccessClaims, id, itemID string, progress ItemProgressEnum, opts ...RetrieveOptsFunc) (*Order, error)
	// AssignItemCraftsman assigns an item to a craftsman ("" unassigns).
	// Admins only.
	AssignItemCraftsman(ctx context.Context, claims *jwtadapter.AccessClaims, id, itemID, craftsmanID string) (*Order, error)
	// GetMyWork lists the craftsman's open orders that have items assigned
	// to them, newest first.
	GetMyWork(ctx context.Context, claims *jwtadapter.AccessClaims) ([]Order, error)
}
