package order

import (
	"io"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
)

type OrderService interface {
	GetOrders(claims *jwtadapter.AccessClaims, opts ...RetrieveOptsFunc) ([]Order, error)
	GetOrderByID(claims *jwtadapter.AccessClaims, id string, opts ...RetrieveOptsFunc) (*Order, error)
	CreateOrder(claims *jwtadapter.AccessClaims, ord *Order, opts ...RetrieveOptsFunc) (*Order, error)
	UpdateOrderByID(claims *jwtadapter.AccessClaims, id string, ord *Order, opts ...RetrieveOptsFunc) (*Order, error)

	// Storefront: the signed-in customer's own orders.

	// PlaceStorefrontOrder orders the customer's cart: it re-checks every
	// line against the catalog, prices shipping, takes in-stock units,
	// saves the order and clears the cart. Submitting the same input.Token
	// again returns the order already placed.
	PlaceStorefrontOrder(claims *jwtadapter.AccessClaims, input *CheckoutInput) (*Order, error)
	// GetMyOrders lists the customer's orders, newest first.
	GetMyOrders(claims *jwtadapter.AccessClaims) ([]Order, error)
	// GetMyOrderByRef returns one of the customer's orders; others' orders
	// are errs.ErrDocumentNotFound.
	GetMyOrderByRef(claims *jwtadapter.AccessClaims, ref string) (*Order, error)
	// AddPaymentProof stores a deposit transfer proof (image or PDF) on the
	// customer's order and marks the deposit as proof submitted.
	AddPaymentProof(claims *jwtadapter.AccessClaims, ref string, r io.Reader, note string) (*Order, error)
	// OpenMyPaymentProof opens a proof of the customer's order. The caller
	// closes the reader.
	OpenMyPaymentProof(claims *jwtadapter.AccessClaims, ref, proofID string) (io.ReadCloser, *Proof, error)

	// Staff deposit handling.

	// OpenPaymentProof opens any order's proof. Staff only.
	OpenPaymentProof(claims *jwtadapter.AccessClaims, id, proofID string) (io.ReadCloser, *Proof, error)
	// ConfirmDeposit records the deposit as received and confirms a pending
	// order.
	ConfirmDeposit(claims *jwtadapter.AccessClaims, id string) (*Order, error)
	// RejectDepositProof sends the deposit back to awaiting, with a note
	// for the customer.
	RejectDepositProof(claims *jwtadapter.AccessClaims, id, note string) (*Order, error)
	// SetDepositPercent overrides the deposit as a percent of the subtotal
	// (0 drops it), while it isn't confirmed yet.
	SetDepositPercent(claims *jwtadapter.AccessClaims, id string, percent float64) (*Order, error)
}
