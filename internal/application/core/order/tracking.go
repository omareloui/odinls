package order

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

const maxCancelNoteLen = 500

var (
	// ErrCannotCancel is a cancel of an order past the point it can be
	// canceled (for customers: once crafting started).
	ErrCannotCancel = errors.New("this order can't be canceled at this stage")
	// ErrOrderClosed is a change to a canceled, expired or completed order.
	ErrOrderClosed = errors.New("this order is closed")
	// ErrInvalidProgress is an unknown item progress.
	ErrInvalidProgress = errors.New("choose a valid progress")
	// ErrNotCraftsman is an item assigned to someone who isn't a craftsman.
	ErrNotCraftsman = errors.New("choose a craftsman")
)

// UserFinder looks users up (to check craftsman assignments).
type UserFinder interface {
	GetUserByID(ctx context.Context, id string) (*user.User, error)
}

// StatusChange is one entry of an order's status history.
type StatusChange struct {
	Status   StatusEnum `json:"status" bson:"status"`
	At       time.Time  `json:"at" bson:"at"`
	ByUserID string     `json:"-" bson:"by,omitempty"`
	Note     string     `json:"note,omitzero" bson:"note,omitempty"`
}

// Refund is money staff paid back to the customer.
type Refund struct {
	Amount   float64          `json:"amount" bson:"amount" validate:"gt=0"`
	Date     time.Time        `json:"date" bson:"date"`
	Method   RefundMethodEnum `json:"method" bson:"method" conform:"trim,upper" validate:"required,oneof=INSTAPAY VODAFONE_CASH BANK_TRANSFER CASH"`
	Note     string           `json:"note,omitzero" bson:"note,omitempty" conform:"trim" validate:"max=500"`
	ByUserID string           `json:"-" bson:"by,omitempty"`
	// PaymentID and ProviderRef identify an online refund: the payment it
	// went back through and the provider's refund reference.
	PaymentID   string `json:"payment_id,omitzero" bson:"payment_id,omitempty"`
	ProviderRef string `json:"provider_ref,omitzero" bson:"provider_ref,omitempty"`
}

// IsClosed reports whether the order is canceled or expired.
func (o *Order) IsClosed() bool {
	return isClosed(o)
}

// IsFinished reports whether the order is closed or completed: nothing
// about it should change anymore.
func (o *Order) IsFinished() bool {
	return isClosed(o) || o.Status == StatusCompleted
}

// MaterialsCommitted reports whether materials were bought or cut for the
// order.
func (o *Order) MaterialsCommitted() bool {
	return !o.MaterialsCommittedAt.IsZero()
}

// CustomerCanCancel reports whether the customer may still cancel: the
// order isn't confirmed past crafting and no piece went beyond design.
func (o *Order) CustomerCanCancel() bool {
	if o.Status != StatusPendingConfirmation && o.Status != StatusConfirmed && o.Status != "" {
		return false
	}
	for _, it := range o.Items {
		switch it.Progress {
		case "", ItemProgressNotStarted, ItemProgressDesigning:
		default:
			return false
		}
	}
	return true
}

// StaffCanCancel reports whether staff may cancel the order.
func (o *Order) StaffCanCancel() bool {
	return !o.IsFinished()
}

// depositPaid reports whether the customer paid (or says they paid) the
// deposit.
func (o *Order) depositPaid() bool {
	return o.Deposit.Required() &&
		(o.Deposit.Status == DepositConfirmed || o.Deposit.Status == DepositProofSubmitted)
}

// CancelDepositOutcome is what canceling the order now does to its deposit:
// a paid deposit is refunded unless materials are committed, when it's
// forfeited; an unpaid one is dropped.
func (o *Order) CancelDepositOutcome() DepositStatusEnum {
	switch {
	case !o.Deposit.Required():
		return o.Deposit.Status
	case o.depositPaid() && o.MaterialsCommitted():
		return DepositForfeited
	case o.depositPaid():
		return DepositRefundPending
	case o.Deposit.Status == DepositAwaiting:
		return DepositNone
	default:
		return o.Deposit.Status
	}
}

// RefundedAmount is the sum of the order's refunds.
func (o *Order) RefundedAmount() float64 {
	var sum float64
	for _, r := range o.Refunds {
		sum += r.Amount
	}
	return sum
}

// History is the order's status history, or for orders older than status
// history, its issuance with the current status.
func (o *Order) History() []StatusChange {
	if len(o.StatusHistory) > 0 {
		return o.StatusHistory
	}
	return []StatusChange{{Status: o.Status, At: o.Timeline.IssuanceDate}}
}

// setStatus moves the order to status, recording the change, stamping the
// matching timeline date and, for in progress, the materials commitment.
func (o *Order) setStatus(status StatusEnum, by, note string, at time.Time) {
	if status == o.Status && len(o.StatusHistory) > 0 {
		return
	}
	// Orders older than status history start from their issuance.
	if len(o.StatusHistory) == 0 && o.Status != "" && o.Status != status {
		o.StatusHistory = append(o.StatusHistory, StatusChange{Status: o.Status, At: o.Timeline.IssuanceDate})
	}
	o.Status = status
	o.StatusHistory = append(o.StatusHistory, StatusChange{Status: status, At: at, ByUserID: by, Note: note})

	after := func(t time.Time) bool { return t.After(o.Timeline.IssuanceDate) }
	switch status {
	case StatusInProgress:
		o.commitMaterials(at)
	case StatusShipping:
		if o.Timeline.ShippedOn.IsZero() && after(at) {
			o.Timeline.ShippedOn = at
		}
	case StatusCompleted, StatusCanceled, StatusExpired:
		if o.Timeline.ResolvedOn.IsZero() && after(at) {
			o.Timeline.ResolvedOn = at
		}
	}
}

func (o *Order) commitMaterials(at time.Time) {
	if o.MaterialsCommittedAt.IsZero() {
		o.MaterialsCommittedAt = at
	}
}

// cancel cancels the order and settles its deposit. It returns the stock
// the order held, to put back once the order is saved.
func (o *Order) cancel(by CanceledByEnum, byUser, note string, at time.Time) []product.CheckoutLine {
	o.Deposit.Status = o.CancelDepositOutcome()
	o.Deposit.RejectionNote = ""
	o.CanceledBy = by
	o.setStatus(StatusCanceled, byUser, note, at)

	var held []product.CheckoutLine
	for i := range o.Items {
		if l, ok := heldStock(&o.Items[i]); ok {
			held = append(held, l)
			o.Items[i].Snapshot.StockReserved = false
		}
	}
	return held
}

// heldStock is the in-stock units the item took at checkout.
func heldStock(it *Item) (product.CheckoutLine, bool) {
	if !it.Snapshot.StockReserved || it.Quantity == 0 {
		return product.CheckoutLine{}, false
	}
	return product.CheckoutLine{
		VariantID: it.Snapshot.VariantID,
		Quantity:  int(it.Quantity),
		StockMode: product.InStock,
	}, true
}

func trimNote(note string, max int) string {
	note = strings.TrimSpace(note)
	if r := []rune(note); len(r) > max {
		note = string(r[:max])
	}
	return note
}

// releaseHeld puts canceled stock back, in the transaction that saves the
// order.
func (s *orderService) releaseHeld(ctx context.Context, ord *Order, held []product.CheckoutLine) error {
	if len(held) == 0 {
		return nil
	}
	if err := s.productService.ReleaseStock(ctx, held); err != nil {
		return err
	}
	logger.FromCtx(ctx).Info("restored stock of a canceled order",
		zap.String("order", ord.ID), zap.Int("lines", len(held)))
	return nil
}

func (s *orderService) CancelMyOrder(ctx context.Context, claims *jwtadapter.AccessClaims, ref, reason string) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		ord, err := s.GetMyOrderByRef(ctx, claims, ref)
		if err != nil {
			return nil, err
		}
		if !ord.CustomerCanCancel() {
			return nil, ErrCannotCancel
		}
		held := ord.cancel(CanceledByCustomer, claims.ID, trimNote(reason, maxCancelNoteLen), time.Now())
		updated, err := s.repo.UpdateOrderByID(ctx, ord.ID, ord)
		if err != nil {
			return nil, err
		}
		if err := s.releaseHeld(ctx, updated, held); err != nil {
			return nil, err
		}
		s.publish(ctx, Canceled{Order: updated})
		return updated, nil
	})
}

func (s *orderService) CancelOrder(ctx context.Context, claims *jwtadapter.AccessClaims, id, reason string) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		ord, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if !ord.StaffCanCancel() {
			return nil, ErrCannotCancel
		}
		held := ord.cancel(CanceledByStaff, claims.ID, trimNote(reason, maxCancelNoteLen), time.Now())
		updated, err := s.repo.UpdateOrderByID(ctx, id, ord, WithPopulatedClient)
		if err != nil {
			return nil, err
		}
		if err := s.releaseHeld(ctx, updated, held); err != nil {
			return nil, err
		}
		s.publish(ctx, Canceled{Order: updated})
		return updated, nil
	})
}

func (s *orderService) RecordRefund(ctx context.Context, claims *jwtadapter.AccessClaims, id string, refund *Refund) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		ord, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}
		// Money paid online goes back online (see RecordOnlineRefund).
		if ord.Deposit.Status != DepositRefundPending || ord.OnlineRefundDue() > 0 {
			return nil, ErrDepositClosed
		}

		if err := s.sanitizer.SanitizeStruct(refund); err != nil {
			return nil, errs.ErrSanitizer
		}
		if err := s.validator.Validate(refund); err != nil {
			return nil, err
		}
		if refund.Date.IsZero() {
			refund.Date = time.Now()
		}
		refund.ByUserID = claims.ID
		refund.PaymentID, refund.ProviderRef = "", ""

		ord.Refunds = append(ord.Refunds, *refund)
		ord.Deposit.Status = DepositRefunded
		updated, err := s.repo.UpdateOrderByID(ctx, id, ord, WithPopulatedClient)
		if err != nil {
			return nil, err
		}
		s.publish(ctx, RefundRecorded{Order: updated, Refund: *refund})
		return updated, nil
	})
}

func (s *orderService) SetMaterialsCommitted(ctx context.Context, claims *jwtadapter.AccessClaims, id string, committed bool) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}
		ord, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if ord.IsFinished() {
			return nil, ErrOrderClosed
		}
		if committed {
			ord.commitMaterials(time.Now())
		} else {
			ord.MaterialsCommittedAt = time.Time{}
		}
		return s.repo.UpdateOrderByID(ctx, id, ord, WithPopulatedClient)
	})
}

// canWorkOn reports whether claims may update the item's progress: admins,
// and the craftsman it's assigned to.
func canWorkOn(claims *jwtadapter.AccessClaims, it *Item) bool {
	if claims == nil {
		return false
	}
	if claims.Role.IsAdmin() {
		return true
	}
	return claims.IsCraftsman() && it.CraftsmanID != "" && it.CraftsmanID == claims.ID
}

func itemByID(ord *Order, itemID string) (*Item, bool) {
	idx := slices.IndexFunc(ord.Items, func(it Item) bool { return it.ID == itemID })
	if idx == -1 {
		return nil, false
	}
	return &ord.Items[idx], true
}

func (s *orderService) UpdateItemProgress(ctx context.Context, claims *jwtadapter.AccessClaims, id, itemID string, progress ItemProgressEnum, options ...RetrieveOptsFunc) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if claims == nil || !claims.IsStaff() {
			return nil, errs.ErrForbidden
		}
		ord, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}
		it, ok := itemByID(ord, itemID)
		if !ok {
			return nil, fmt.Errorf("item %q of order %q: %w", itemID, id, errs.ErrDocumentNotFound)
		}
		if !canWorkOn(claims, it) {
			return nil, errs.ErrForbidden
		}
		if !progress.IsValid() {
			return nil, ErrInvalidProgress
		}
		if ord.IsFinished() {
			return nil, ErrOrderClosed
		}

		if progress.committed() && !it.Progress.committed() {
			ord.commitMaterials(time.Now())
		}
		it.Progress = progress
		return s.repo.UpdateOrderByID(ctx, id, ord, options...)
	})
}

func (s *orderService) AssignItemCraftsman(ctx context.Context, claims *jwtadapter.AccessClaims, id, itemID, craftsmanID string) (*Order, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Order, error) {
		if claims == nil || !claims.Role.IsAdmin() {
			return nil, errs.ErrForbidden
		}
		ord, err := s.repo.GetOrderByID(ctx, id)
		if err != nil {
			return nil, err
		}
		it, ok := itemByID(ord, itemID)
		if !ok {
			return nil, fmt.Errorf("item %q of order %q: %w", itemID, id, errs.ErrDocumentNotFound)
		}
		if ord.IsFinished() {
			return nil, ErrOrderClosed
		}

		craftsmanID = strings.TrimSpace(craftsmanID)
		if craftsmanID != "" {
			usr, err := s.users.GetUserByID(ctx, craftsmanID)
			if errors.Is(err, errs.ErrDocumentNotFound) || errors.Is(err, errs.ErrInvalidID) {
				return nil, ErrNotCraftsman
			}
			if err != nil {
				return nil, err
			}
			if !usr.IsCraftsman() {
				return nil, ErrNotCraftsman
			}
		}
		it.CraftsmanID = craftsmanID
		return s.repo.UpdateOrderByID(ctx, id, ord, WithPopulatedClient)
	})
}

func (s *orderService) GetMyWork(ctx context.Context, claims *jwtadapter.AccessClaims) ([]Order, error) {
	if claims == nil || !claims.IsCraftsman() || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	ords, err := s.repo.GetOrdersByCraftsmanID(ctx, claims.ID)
	if err != nil {
		return nil, err
	}
	open := ords[:0]
	for _, o := range ords {
		if !o.IsFinished() {
			open = append(open, o)
		}
	}
	return open, nil
}
