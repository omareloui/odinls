package order

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/aidarkhanov/nanoid"
	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

const maxCheckoutTokenLen = 64

var (
	ErrCartEmpty = errors.New("the cart is empty")
	// ErrCartChanged means some cart lines can't be ordered anymore (sold
	// out, unpublished, not enough stock); the customer should review the
	// cart.
	ErrCartChanged = errors.New("some items in the cart changed")
	// ErrInvalidCheckout is a checkout submitted without a valid token.
	ErrInvalidCheckout = errors.New("invalid checkout, please try again")
	// ErrAddressRequired is a delivery without a (known) address.
	ErrAddressRequired = errors.New("choose a delivery address")
)

// CheckoutInput is what the customer picks at checkout.
type CheckoutInput struct {
	// Token is the checkout form's one-time token (see Order.CheckoutToken).
	Token          string          `validate:"-"`
	ShippingMethod shipping.Method `conform:"trim,upper" validate:"required,oneof=DELIVERY PICKUP"`
	// AddressID is a saved address to deliver to. When empty, delivery
	// goes to NewAddress.
	AddressID string `conform:"trim" validate:"-"`
	// NewAddress is validated on its own, only when it's used.
	NewAddress client.Address `validate:"-"`
	Note       string         `conform:"trim" validate:"max=1000"`
}

// UsesNewAddress reports whether the order is delivered to NewAddress.
func (in *CheckoutInput) UsesNewAddress() bool {
	return in.ShippingMethod == shipping.Delivery && in.AddressID == ""
}

// DepositForLines is the deposit for ordering lines: each line asks for its
// DepositPercent of the line's total (the product's, raised to the store's
// custom-work minimum for personalized lines). The amount is rounded up to
// a whole pound; Percent is the resulting share of the subtotal.
func DepositForLines(lines []product.CheckoutLine) Deposit {
	var subtotal, amount float64
	for _, l := range lines {
		t := l.Total()
		subtotal += t
		amount += t * l.DepositPercent / 100
	}
	return depositFor(subtotal, amount)
}

// DepositForPercent is a deposit of percent of subtotal, rounded up to a
// whole pound.
func DepositForPercent(subtotal, percent float64) Deposit {
	return depositFor(subtotal, subtotal*percent/100)
}

func depositFor(subtotal, amount float64) Deposit {
	// Drop float noise (e.g. 99.99999999) before rounding up.
	amount = math.Ceil(math.Round(amount*100)/100 - 1e-9)
	if amount <= 0 || subtotal <= 0 {
		return Deposit{Status: DepositNone}
	}
	amount = min(amount, math.Ceil(subtotal))
	return Deposit{
		Percent: math.Round(amount/subtotal*10000) / 100,
		Amount:  amount,
		Status:  DepositAwaiting,
	}
}

func (s *orderService) PlaceStorefrontOrder(ctx context.Context, claims *jwtadapter.AccessClaims, in *CheckoutInput) (*Order, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	in.Token = strings.TrimSpace(in.Token)
	if in.Token == "" || len(in.Token) > maxCheckoutTokenLen {
		return nil, ErrInvalidCheckout
	}

	// Stock, the order number, the order and the cleared cart are saved
	// together or not at all.
	var cli *client.Client
	created, err := interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		var err error
		if cli, err = s.clients.GetClientByUserID(ctx, claims, claims.ID); err != nil {
			return nil, err
		}

		// A repeated submit returns the order the first one placed.
		if existing, err := s.repo.GetOrderByCheckoutToken(ctx, cli.ID, in.Token); err == nil {
			return existing, nil
		} else if !errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, err
		}

		c, err := s.carts.GetMyCart(ctx, claims)
		if err != nil {
			return nil, err
		}
		if len(c.Items) == 0 {
			return nil, ErrCartEmpty
		}

		lines, err := s.productService.ResolveLines(ctx, claims, c.LineRequests())
		if err != nil {
			return nil, err
		}
		for _, l := range lines {
			if !l.OK() {
				return nil, ErrCartChanged
			}
		}

		ord, err := s.buildStorefrontOrder(ctx, claims, cli, lines, in)
		if err != nil {
			return nil, err
		}

		if err := s.productService.ReserveStock(ctx, lines); err != nil {
			if errors.Is(err, product.ErrOutOfStock) {
				return nil, ErrCartChanged
			}
			return nil, err
		}

		created, err := s.insertStorefrontOrder(ctx, ord)
		if err != nil {
			return nil, err
		}
		if err := s.carts.Clear(ctx, claims); err != nil {
			return nil, err
		}
		s.publish(ctx, Placed{Order: created})
		return created, nil
	})
	// Lost a race with a concurrent submit of the same checkout: what this
	// one wrote is rolled back, the first one's order stands.
	if errors.Is(err, errs.ErrDocumentAlreadyExists) && cli != nil {
		if existing, gerr := s.repo.GetOrderByCheckoutToken(ctx, cli.ID, in.Token); gerr == nil {
			return existing, nil
		}
	}
	return created, err
}

// buildStorefrontOrder makes the order for lines and the checkout choices,
// validating the shipping option and address.
func (s *orderService) buildStorefrontOrder(ctx context.Context, claims *jwtadapter.AccessClaims, cli *client.Client, lines []product.CheckoutLine, in *CheckoutInput) (*Order, error) {
	ord, err := s.newCustomerOrder(ctx, claims, cli, in, SourceStorefront)
	if err != nil {
		return nil, err
	}

	for _, l := range lines {
		ord.Items = append(ord.Items, Item{
			Progress: ItemProgressNotStarted,
			Quantity: uint16(l.Quantity),
			Snapshot: ItemSnapshot{
				ProductID:     l.ProductID,
				ProductName:   l.ProductName,
				Category:      l.Category,
				VariantID:     l.VariantID,
				VariantName:   l.VariantName,
				SKU:           l.SKU,
				Options:       l.Options,
				Price:         l.UnitPrice,
				TimeToCraft:   l.TimeToCraft,
				StockReserved: l.StockMode == product.InStock,

				Personalization: l.Personalization,
				Surcharge:       l.Surcharge,
			},
		})
	}
	ord.Deposit = DepositForLines(lines)
	return s.finishCustomerOrder(claims, ord)
}

// newCustomerOrder starts a customer's order from their checkout choices:
// it validates them and sets the customer, shipping method, address and
// fee. Items and the deposit are the caller's.
func (s *orderService) newCustomerOrder(ctx context.Context, claims *jwtadapter.AccessClaims, cli *client.Client, in *CheckoutInput, source SourceEnum) (*Order, error) {
	if err := s.sanitizer.SanitizeStruct(in); err != nil {
		return nil, errs.ErrSanitizer
	}
	if err := s.validator.Validate(in); err != nil {
		return nil, err
	}

	ord := &Order{
		ClientID:       cli.ID,
		CustomerName:   claims.Name.FullName(),
		CustomerEmail:  claims.Email,
		Source:         source,
		PaymentMethod:  PaymentCOD,
		ShippingMethod: in.ShippingMethod,
		CheckoutToken:  in.Token,
		Note:           in.Note,
		PriceAddons:    []PriceAddon{},
		Timeline:       Timeline{IssuanceDate: time.Now()},
	}

	var gov shipping.Governorate
	if in.ShippingMethod == shipping.Delivery {
		addr, err := s.checkoutAddress(cli, in)
		if err != nil {
			return nil, err
		}
		ord.ShippingAddress = addr
		ord.CustomerPhone = addr.Phone
		gov = addr.Governorate
	}

	quote, err := s.shipping.Quote(ctx, in.ShippingMethod, gov)
	if err != nil {
		return nil, err
	}
	ord.ShippingDays = quote.EstimatedDays
	if quote.Fee > 0 {
		ord.PriceAddons = append(ord.PriceAddons, PriceAddon{Kind: PriceAddonKindShipping, Amount: quote.Fee})
	}
	return ord, nil
}

// finishCustomerOrder puts a new customer order in pending confirmation
// and validates it.
func (s *orderService) finishCustomerOrder(claims *jwtadapter.AccessClaims, ord *Order) (*Order, error) {
	ord.Status = ""
	ord.setStatus(StatusPendingConfirmation, claims.ID, "", ord.Timeline.IssuanceDate)
	if err := s.sanitizeAndValidate(ord, &formmap.ValidationError{Errors: formmap.Errors{}}); err != nil {
		return nil, err
	}
	return ord, nil
}

// checkoutAddress is a copy of the saved address the customer picked, or
// their validated new address.
func (s *orderService) checkoutAddress(cli *client.Client, in *CheckoutInput) (*client.Address, error) {
	if !in.UsesNewAddress() {
		saved, ok := cli.AddressByID(in.AddressID)
		if !ok {
			return nil, ErrAddressRequired
		}
		addr := *saved
		return &addr, nil
	}

	addr := in.NewAddress
	addr.ID, addr.IsDefault = "", false
	if err := s.sanitizer.SanitizeStruct(&addr); err != nil {
		return nil, errs.ErrSanitizer
	}
	in.NewAddress = addr

	verr := &formmap.ValidationError{Errors: formmap.Errors{}}
	if err := s.validator.Validate(&addr); err != nil {
		for k, v := range err.Errors {
			verr.Errors["NewAddress."+k] = v
		}
	}
	if !addr.Governorate.IsValid() {
		verr.Errors["NewAddress.Governorate"] = formmap.ValidationField{Tag: "required", Field: "Governorate"}
	}
	if !verr.IsEmpty() {
		return nil, verr
	}
	return &addr, nil
}

func (s *orderService) insertStorefrontOrder(ctx context.Context, ord *Order) (*Order, error) {
	num, err := s.counterService.NextOrderNumber(ctx)
	if err != nil {
		return nil, err
	}
	ord.Number = num
	if ord.Ref, err = nanoid.Generate(refAlphabet, refSize); err != nil {
		return nil, err
	}
	return s.repo.CreateOrder(ctx, ord)
}

// myClient is the signed-in user's client.
func (s *orderService) myClient(ctx context.Context, claims *jwtadapter.AccessClaims) (*client.Client, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	return s.clients.GetClientByUserID(ctx, claims, claims.ID)
}

func (s *orderService) GetMyOrders(ctx context.Context, claims *jwtadapter.AccessClaims) ([]Order, error) {
	cli, err := s.myClient(ctx, claims)
	if errors.Is(err, errs.ErrDocumentNotFound) {
		return []Order{}, nil
	}
	if err != nil {
		return nil, err
	}
	return s.repo.GetOrdersByClientID(ctx, cli.ID)
}

func (s *orderService) GetMyOrderByRef(ctx context.Context, claims *jwtadapter.AccessClaims, ref string) (*Order, error) {
	cli, err := s.myClient(ctx, claims)
	if err != nil {
		if errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, errs.ErrDocumentNotFound
		}
		return nil, err
	}
	ref = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(ref), "-", ""))
	if ref == "" || len(ref) > refSize {
		return nil, errs.ErrDocumentNotFound
	}
	ord, err := s.repo.GetOrderByRef(ctx, ref)
	if err != nil {
		return nil, err
	}
	// Someone else's order is as good as missing.
	if ord.ClientID != cli.ID {
		return nil, fmt.Errorf("order %q of another client: %w", ref, errs.ErrDocumentNotFound)
	}
	return ord, nil
}
