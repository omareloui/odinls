package customrequest

import (
	"context"
	"io"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/order"
)

// CustomRequestService handles custom requests. Customer methods act only
// on the claims' own requests (others' are errs.ErrDocumentNotFound);
// staff methods need staff claims (reads) or admin/craftsman claims
// (writes). Quotes past their ValidUntil read as expired.
type CustomRequestService interface {
	// Customer.

	// SubmitRequest files a new request with up to MaxImages reference
	// images (JPEG, PNG or WebP).
	SubmitRequest(ctx context.Context, claims *jwtadapter.AccessClaims, in *RequestInput, images []io.Reader) (*CustomRequest, error)
	// GetMyRequests lists the customer's requests, newest first.
	GetMyRequests(ctx context.Context, claims *jwtadapter.AccessClaims) ([]CustomRequest, error)
	GetMyRequestByRef(ctx context.Context, claims *jwtadapter.AccessClaims, ref string) (*CustomRequest, error)
	// AcceptQuote places the quote's order with the customer's shipping
	// choices (see order.OrderService.PlaceCustomOrder). Accepting again
	// returns the same order.
	AcceptQuote(ctx context.Context, claims *jwtadapter.AccessClaims, ref string, checkout *order.CheckoutInput) (*CustomRequest, *order.Order, error)
	// WithdrawMyRequest declines the quote, or cancels a request that has
	// none (or an expired one).
	WithdrawMyRequest(ctx context.Context, claims *jwtadapter.AccessClaims, ref, reason string) (*CustomRequest, error)
	// PostMyMessage adds the customer's message to the thread.
	PostMyMessage(ctx context.Context, claims *jwtadapter.AccessClaims, ref, body string) (*CustomRequest, error)
	// OpenMyImage opens a reference image of the customer's request. The
	// caller closes the reader.
	OpenMyImage(ctx context.Context, claims *jwtadapter.AccessClaims, ref, imageID string) (io.ReadCloser, *Attachment, error)

	// MinDepositPercent is the least deposit a quote can ask for.
	MinDepositPercent(ctx context.Context) float64

	// Staff.

	// GetRequests lists requests, newest first, optionally only those with
	// status.
	GetRequests(ctx context.Context, claims *jwtadapter.AccessClaims, status StatusEnum) ([]CustomRequest, error)
	GetRequestByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string) (*CustomRequest, error)
	// SendQuote quotes (or re-quotes) a request.
	SendQuote(ctx context.Context, claims *jwtadapter.AccessClaims, id string, in *QuoteInput) (*CustomRequest, error)
	// DeclineRequest turns a request down.
	DeclineRequest(ctx context.Context, claims *jwtadapter.AccessClaims, id, reason string) (*CustomRequest, error)
	// PostStaffMessage adds a staff message to the thread.
	PostStaffMessage(ctx context.Context, claims *jwtadapter.AccessClaims, id, body string) (*CustomRequest, error)
	// OpenImage opens any request's reference image.
	OpenImage(ctx context.Context, claims *jwtadapter.AccessClaims, id, imageID string) (io.ReadCloser, *Attachment, error)
}
