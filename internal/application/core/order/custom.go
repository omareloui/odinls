package order

import (
	"context"
	"errors"
	"strings"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
)

// CustomOrderInput is an accepted custom request's quote, ordered by the
// customer it was quoted to.
type CustomOrderInput struct {
	// RequestRef is the custom request's ref, kept on the order.
	RequestRef string
	// Name is the piece's name on the order.
	Name     string
	Category product.CategoryEnum
	// Price is the quoted price of the piece.
	Price          float64
	DepositPercent float64
	// LeadTimeDays sets the order's due date.
	LeadTimeDays int
	// Checkout holds the customer's shipping choices. Its Token makes
	// placing idempotent: use one per request.
	Checkout CheckoutInput
}

func (s *orderService) PlaceCustomOrder(ctx context.Context, claims *jwtadapter.AccessClaims, in *CustomOrderInput) (*Order, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	in.Checkout.Token = strings.TrimSpace(in.Checkout.Token)
	if in.Checkout.Token == "" || len(in.Checkout.Token) > maxCheckoutTokenLen || in.Price <= 0 {
		return nil, ErrInvalidCheckout
	}

	cli, err := s.clients.GetClientByUserID(ctx, claims, claims.ID)
	if err != nil {
		return nil, err
	}

	if existing, err := s.repo.GetOrderByCheckoutToken(ctx, cli.ID, in.Checkout.Token); err == nil {
		return existing, nil
	} else if !errors.Is(err, errs.ErrDocumentNotFound) {
		return nil, err
	}

	ord, err := s.newCustomerOrder(ctx, claims, cli, &in.Checkout, SourceCustomRequest)
	if err != nil {
		return nil, err
	}
	ord.CustomRequestRef = in.RequestRef
	ord.Items = []Item{{
		Progress: ItemProgressNotStarted,
		Quantity: 1,
		Snapshot: ItemSnapshot{
			Custom:      true,
			ProductName: in.Name,
			Category:    in.Category,
			Price:       in.Price,
		},
	}}
	if in.LeadTimeDays > 0 {
		ord.Timeline.DueDate = ord.Timeline.IssuanceDate.AddDate(0, 0, in.LeadTimeDays)
	}
	ord.Deposit = DepositForPercent(in.Price, in.DepositPercent)

	if ord, err = s.finishCustomerOrder(claims, ord); err != nil {
		return nil, err
	}

	created, err := s.insertStorefrontOrder(ctx, ord)
	if err != nil {
		// Lost a race with a concurrent accept of the same quote.
		if errors.Is(err, errs.ErrDocumentAlreadyExists) {
			if existing, gerr := s.repo.GetOrderByCheckoutToken(ctx, cli.ID, in.Checkout.Token); gerr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	s.publish(ctx, Placed{Order: created})
	return created, nil
}
