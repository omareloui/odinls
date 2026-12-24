package order

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/aidarkhanov/nanoid"
	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/cart"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/counter"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

const (
	refAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	refSize     = 8
)

type orderService struct {
	repo           OrderRepository
	tx             interfaces.Transactor
	validator      interfaces.Validator
	sanitizer      interfaces.Sanitizer
	productService product.ProductService
	counterService counter.CounterService

	carts    cart.CartService
	clients  client.ClientService
	shipping shipping.ShippingService
	files    interfaces.FileStore
	users    UserFinder
	events   events.Publisher
}

// StorefrontDeps are what customer orders need on top of staff orders.
type StorefrontDeps struct {
	Carts    cart.CartService
	Clients  client.ClientService
	Shipping shipping.ShippingService
	// Files stores payment proofs (private).
	Files interfaces.FileStore
	// Users checks craftsman assignments.
	Users UserFinder
	// Events gets order events (placed, status changes, ...) once the
	// write commits. Nil drops them.
	Events events.Publisher
}

func NewOrderService(repo OrderRepository, tx interfaces.Transactor, productService product.ProductService, counterService counter.CounterService, validator interfaces.Validator, sanitizer interfaces.Sanitizer, sf StorefrontDeps) *orderService {
	return &orderService{
		repo:           repo,
		tx:             interfaces.OrNoTx(tx),
		validator:      validator,
		sanitizer:      sanitizer,
		productService: productService,
		counterService: counterService,
		carts:          sf.Carts,
		clients:        sf.Clients,
		shipping:       sf.Shipping,
		files:          sf.Files,
		users:          sf.Users,
		events:         events.AfterCommit(sf.Events, interfaces.OrNoTx(tx)),
	}
}

// canRead reports whether the claims can view staff order data.
func canRead(claims *jwtadapter.AccessClaims) bool {
	return claims != nil && claims.IsStaff()
}

// canWrite reports whether the claims can create or update orders: admins and
// craftsmen.
func canWrite(claims *jwtadapter.AccessClaims) bool {
	return claims != nil && (claims.Role.IsAdmin() || claims.IsCraftsman())
}

func (s *orderService) GetOrders(ctx context.Context, claims *jwtadapter.AccessClaims, options ...RetrieveOptsFunc) ([]Order, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}

	return s.repo.GetOrders(ctx, options...)
}

func (s *orderService) GetOrderByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, options ...RetrieveOptsFunc) (*Order, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}

	return s.repo.GetOrderByID(ctx, id, options...)
}

func (s *orderService) CreateOrder(ctx context.Context, claims *jwtadapter.AccessClaims, ord *Order, options ...RetrieveOptsFunc) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		if ord.Timeline.IssuanceDate.IsZero() {
			ord.Timeline.IssuanceDate = time.Now()
		}
		ord.Source = SourceStaff
		ord.Deposit = Deposit{Status: DepositNone}
		ord.CheckoutToken = ""
		ord.Refunds = nil
		ord.CanceledBy = ""
		ord.MaterialsCommittedAt = time.Time{}
		status := ord.Status
		ord.StatusHistory = nil
		ord.Status = ""
		if status != "" {
			ord.setStatus(status, claims.ID, "", time.Now())
		}
		if status == StatusCanceled {
			ord.CanceledBy = CanceledByStaff
		}

		verr := &formmap.ValidationError{Errors: formmap.Errors{}}
		for i := range ord.Items {
			ord.Items[i].ID = ""
			ord.Items[i].Progress = ItemProgressNotStarted
			if err := s.fillItemSnapshot(ctx, claims, &ord.Items[i]); err != nil {
				if !addItemVariantErr(verr, i, err) {
					return nil, err
				}
			}
		}

		if err := s.sanitizeAndValidate(ord, verr); err != nil {
			return nil, err
		}

		num, err := s.counterService.AddOneToOrder(ctx, claims)
		if err != nil {
			return nil, err
		}
		ord.Number = num
		ord.Ref, err = nanoid.Generate(refAlphabet, refSize)
		if err != nil {
			return nil, err
		}

		return s.repo.CreateOrder(ctx, ord, options...)
	})
}

// UpdateOrderByID replaces the editable fields of an order. Fields the edit
// form doesn't carry (ref, number, customer info, item progress/craftsman) are
// kept from the stored order. Items that keep their variant keep their stored
// snapshot, so later product price changes don't reprice existing orders.
func (s *orderService) UpdateOrderByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, uord *Order, options ...RetrieveOptsFunc) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		curr, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}

		uord.ID = id
		uord.Ref = curr.Ref
		uord.Number = curr.Number
		uord.CreatedAt = curr.CreatedAt
		if uord.CustomerName == "" {
			uord.CustomerName = curr.CustomerName
		}
		if uord.CustomerEmail == "" {
			uord.CustomerEmail = curr.CustomerEmail
		}
		if uord.CustomerPhone == "" {
			uord.CustomerPhone = curr.CustomerPhone
		}
		// The edit form doesn't carry these dates yet; keep the stored ones.
		for _, d := range []struct{ dst, src *time.Time }{
			{&uord.Timeline.IssuanceDate, &curr.Timeline.IssuanceDate},
			{&uord.Timeline.DoneOn, &curr.Timeline.DoneOn},
			{&uord.Timeline.ShippedOn, &curr.Timeline.ShippedOn},
			{&uord.Timeline.ResolvedOn, &curr.Timeline.ResolvedOn},
		} {
			if d.dst.IsZero() {
				*d.dst = *d.src
			}
		}
		if len(uord.ReceivedAmounts) == 0 {
			uord.ReceivedAmounts = curr.ReceivedAmounts
		} else {
			keepOnlinePayments(curr, uord)
		}
		// Checkout and payment details have their own flows (deposit actions,
		// proofs); the edit form never changes them.
		uord.Source = curr.Source
		uord.CustomRequestRef = curr.CustomRequestRef
		uord.PaymentMethod = curr.PaymentMethod
		uord.ShippingMethod = curr.ShippingMethod
		uord.ShippingAddress = curr.ShippingAddress
		uord.ShippingDays = curr.ShippingDays
		uord.Deposit = curr.Deposit
		uord.PaymentProofs = curr.PaymentProofs
		uord.CheckoutToken = curr.CheckoutToken
		// Tracking has its own flows too (cancel, refunds, item progress).
		uord.StatusHistory = curr.StatusHistory
		uord.MaterialsCommittedAt = curr.MaterialsCommittedAt
		uord.CanceledBy = curr.CanceledBy
		uord.Refunds = curr.Refunds

		verr := &formmap.ValidationError{Errors: formmap.Errors{}}
		for i := range uord.Items {
			item := &uord.Items[i]

			var prev *Item
			if item.ID != "" {
				if idx := slices.IndexFunc(curr.Items, func(it Item) bool { return it.ID == item.ID }); idx != -1 {
					prev = &curr.Items[idx]
				} else {
					// Unknown item id: treat it as a new item.
					item.ID = ""
				}
			}

			if prev != nil {
				if item.Progress == "" {
					item.Progress = prev.Progress
				}
				if item.CraftsmanID == "" {
					item.CraftsmanID = prev.CraftsmanID
				}
				if prev.Snapshot.VariantID == item.Snapshot.VariantID {
					item.Snapshot = prev.Snapshot
					continue
				}
			}

			if item.Progress == "" {
				item.Progress = ItemProgressNotStarted
			}
			if err := s.fillItemSnapshot(ctx, claims, item); err != nil {
				if !addItemVariantErr(verr, i, err) {
					return nil, err
				}
			}
		}

		// Stock held by items the edit dropped or moved to another variant
		// goes back.
		held := droppedStock(curr, uord)

		newStatus := uord.Status
		uord.Status = curr.Status
		switch {
		case newStatus == curr.Status:
		case isClosed(curr):
			// A canceled order gave its deposit and stock up: no reopening.
			verr.Errors["Status"] = formmap.ValidationField{Tag: "eq", Param: string(curr.Status), Field: "Status"}
		case newStatus == StatusCanceled:
			held = append(held, uord.cancel(CanceledByStaff, claims.ID, "", time.Now())...)
		case newStatus != "":
			uord.setStatus(newStatus, claims.ID, "", time.Now())
		}

		if err := s.sanitizeAndValidate(uord, verr); err != nil {
			return nil, err
		}

		updated, err := s.repo.UpdateOrderByID(ctx, id, uord, options...)
		if err != nil {
			return nil, err
		}
		if err := s.releaseHeld(ctx, updated, held); err != nil {
			return nil, err
		}
		s.publishStatusChange(ctx, updated, curr.Status)
		return updated, nil
	})
}

// droppedStock is the stock held by curr's items that next no longer has
// with the same variant.
func droppedStock(curr, next *Order) []product.CheckoutLine {
	var held []product.CheckoutLine
	for i := range curr.Items {
		l, ok := heldStock(&curr.Items[i])
		if !ok {
			continue
		}
		kept := slices.ContainsFunc(next.Items, func(it Item) bool {
			return it.ID == curr.Items[i].ID && it.Snapshot.VariantID == curr.Items[i].Snapshot.VariantID
		})
		if !kept {
			held = append(held, l)
		}
	}
	return held
}

// fillItemSnapshot copies the current product/variant data into the item's
// snapshot, looking the product up by the item's variant id.
func (s *orderService) fillItemSnapshot(ctx context.Context, claims *jwtadapter.AccessClaims, item *Item) error {
	variantID := item.Snapshot.VariantID
	if variantID == "" {
		return errVariantRequired
	}

	prod, err := s.productService.GetProductByVariantID(ctx, claims, variantID)
	if err != nil {
		return err
	}

	idx := slices.IndexFunc(prod.Variants, func(v product.Variant) bool {
		return v.ID == variantID
	})
	if idx == -1 {
		return fmt.Errorf("variant %q in product %q: %w", variantID, prod.ID, errs.ErrDocumentNotFound)
	}
	variant := prod.Variants[idx]
	variant.ProductSKU = prod.SKU()

	item.Snapshot = ItemSnapshot{
		ProductID:   prod.ID,
		ProductName: prod.Name,
		Category:    prod.Category,
		VariantID:   variant.ID,
		VariantName: variant.Name,
		SKU:         variant.SKU(),
		Options:     variant.Options,
		Price:       variant.Price,
		TimeToCraft: variant.TimeToCraft,
	}
	return nil
}

var errVariantRequired = errors.New("variant required")

// addItemVariantErr records a variant lookup failure as a validation error on
// the item's variant field. It returns false for errors that aren't about the
// variant itself (e.g. forbidden, db failures), which should be returned as is.
func addItemVariantErr(verr *formmap.ValidationError, idx int, err error) bool {
	if !errors.Is(err, errVariantRequired) &&
		!errors.Is(err, errs.ErrDocumentNotFound) &&
		!errors.Is(err, errs.ErrInvalidID) {
		return false
	}
	verr.Errors[fmt.Sprintf("Items[%d].Snapshot.VariantID", idx)] = formmap.ValidationField{
		Tag: "required", Field: "VariantID",
	}
	return true
}

func (s *orderService) sanitizeAndValidate(ord *Order, verr *formmap.ValidationError) error {
	if ord.PriceAddons == nil {
		ord.PriceAddons = []PriceAddon{}
	}

	if err := s.sanitizer.SanitizeStruct(ord); err != nil {
		return errs.ErrSanitizer
	}

	if err := s.validator.Validate(ord); err != nil {
		for k, v := range err.Errors {
			if _, exists := verr.Errors[k]; !exists {
				verr.Errors[k] = v
			}
		}
	}

	if !verr.IsEmpty() {
		return verr
	}
	return nil
}
