package payment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

const (
	// reuseWindow is how long a pending payment's checkout page is handed
	// out again instead of starting a new one.
	reuseWindow    = 30 * time.Minute
	gatewayTimeout = 30 * time.Second
	maxRawLen      = 64 << 10
)

var (
	// ErrUnavailable means online payments (or this provider) are off.
	ErrUnavailable = errors.New("online payments aren't available right now")
	// ErrNotPayable is an order that can't be paid online that way now
	// (e.g. the deposit was already paid).
	ErrNotPayable = errors.New("this order can't be paid online at this stage")
	// ErrGateway is a provider that couldn't start the payment.
	ErrGateway = errors.New("the payment provider couldn't start the payment, please try again")
	// ErrRefundFailed is a refund the provider refused or couldn't take.
	ErrRefundFailed = errors.New("the payment provider couldn't refund the payment")
)

// Orders is what payments need from orders (order.OrderService has it).
type Orders interface {
	GetMyOrderByRef(ctx context.Context, claims *jwtadapter.AccessClaims, ref string) (*order.Order, error)
	GetOrderForPayment(ctx context.Context, id string) (*order.Order, error)
	RecordOnlinePayment(ctx context.Context, in *order.OnlinePayment) (*order.Order, error)
	RecordOnlineRefund(ctx context.Context, orderID string, refund *order.Refund) (*order.Order, error)
}

// StoreSettings gives the site's public URL.
type StoreSettings interface {
	GetStoreSettings(ctx context.Context, claims *jwtadapter.AccessClaims) (*settings.StoreSettings, error)
}

type Deps struct {
	Orders   Orders
	Settings StoreSettings
	// BaseURL is the public origin used when the store settings have no
	// site URL. Online payments are off without either.
	BaseURL string
	// Gateways are the enabled providers.
	Gateways map[ProviderEnum]interfaces.PaymentGateway
	// Sandbox marks the gateways as running in test mode.
	Sandbox bool
	// Go runs background work (refunds after a cancel). Defaults to a new
	// goroutine.
	Go func(func())
	// Now defaults to time.Now.
	Now func() time.Time
}

type service struct {
	repo     PaymentRepository
	tx       interfaces.Transactor
	orders   Orders
	settings StoreSettings
	baseURL  string
	gateways map[ProviderEnum]interfaces.PaymentGateway
	sandbox  bool
	goFn     func(func())
	now      func() time.Time
	// locks serializes the work on one order (webhooks, refunds), so a
	// repeated webhook can't record a payment twice and gateway calls for
	// one order don't overlap. The app runs as one process. Database
	// writes have their own transactions; none is held over a gateway
	// call.
	locks keyedMutex
}

func NewPaymentService(repo PaymentRepository, tx interfaces.Transactor, deps Deps) *service {
	s := &service{
		repo:     repo,
		tx:       interfaces.OrNoTx(tx),
		orders:   deps.Orders,
		settings: deps.Settings,
		baseURL:  strings.TrimRight(deps.BaseURL, "/"),
		gateways: map[ProviderEnum]interfaces.PaymentGateway{},
		sandbox:  deps.Sandbox,
		goFn:     deps.Go,
		now:      deps.Now,
	}
	for p, g := range deps.Gateways {
		if g != nil && p.IsOnline() {
			s.gateways[p] = g
		}
	}
	if s.goFn == nil {
		s.goFn = func(f func()) { go f() }
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

func (s *service) Providers(ctx context.Context) []ProviderEnum {
	if s.siteURL(ctx) == "" {
		return nil
	}
	var out []ProviderEnum
	for _, p := range OnlineProviders() {
		if _, ok := s.gateways[p]; ok {
			out = append(out, p)
		}
	}
	return out
}

func (s *service) Sandbox(ctx context.Context) bool {
	return s.sandbox
}

// siteURL is the public origin the providers send customers and webhooks
// back to.
func (s *service) siteURL(ctx context.Context) string {
	if s.settings != nil {
		if st, err := s.settings.GetStoreSettings(ctx, nil); err == nil && st != nil && st.SiteURL != "" {
			return strings.TrimRight(st.SiteURL, "/")
		}
	}
	return s.baseURL
}

func (s *service) StartMyPayment(ctx context.Context, claims *jwtadapter.AccessClaims, orderRef string, provider ProviderEnum, purpose order.PaymentPurposeEnum) (*Payment, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	gw, ok := s.gateways[provider]
	base := s.siteURL(ctx)
	if !ok || base == "" {
		return nil, ErrUnavailable
	}
	ord, err := s.orders.GetMyOrderByRef(ctx, claims, orderRef)
	if err != nil {
		return nil, err
	}

	unlock := s.locks.lock(ord.ID)
	defer unlock()

	amount, ok := ord.OnlineAmount(purpose)
	if !ok {
		return nil, ErrNotPayable
	}

	// Reuse a recent pending payment, or save a new one, then talk to the
	// gateway outside the transaction.
	reused := false
	p, err := interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Payment, error) {
		now := s.now()
		existing, err := s.repo.GetPaymentsByOrderID(ctx, ord.ID)
		if err != nil {
			return nil, err
		}
		for i := range existing {
			p := &existing[i]
			if p.Status == StatusPending && p.Provider == provider && p.Purpose == purpose &&
				p.Amount == amount && p.RedirectURL != "" && now.Sub(p.CreatedAt) < reuseWindow {
				reused = true
				return p, nil
			}
		}

		return s.repo.CreatePayment(ctx, &Payment{
			OrderID:   ord.ID,
			OrderRef:  ord.Ref,
			Provider:  provider,
			Purpose:   purpose,
			Amount:    amount,
			Currency:  Currency,
			Status:    StatusPending,
			CreatedAt: now,
			UpdatedAt: now,
		})
	})
	if err != nil || reused {
		return p, err
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayTimeout)
	defer cancel()
	sess, err := gw.CreateCheckout(ctx, interfaces.CheckoutRequest{
		MerchantRef: p.ID,
		AmountCents: toCents(amount),
		Currency:    Currency,
		Description: description(ord, purpose),
		Customer:    customerOf(ord),
		ReturnURL:   base + ReturnPath(ord.Ref, p.ID),
		CancelURL:   base + CancelPath(ord.Ref),
		WebhookURL:  base + WebhookPath(provider),
	})
	if err != nil || sess == nil || sess.RedirectURL == "" {
		logger.FromCtx(ctx).Error("starting an online payment",
			zap.String("provider", string(provider)), zap.String("payment", p.ID), zap.Error(err))
		p.Status = StatusFailed
		p.FailureReason = "The payment couldn't be started."
		p.UpdatedAt = s.now()
		if _, uerr := s.repo.UpdatePayment(ctx, p); uerr != nil {
			logger.FromCtx(ctx).Error("saving a failed payment", zap.String("payment", p.ID), zap.Error(uerr))
		}
		return nil, ErrGateway
	}

	p.RedirectURL = sess.RedirectURL
	p.SessionRef = sess.SessionRef
	p.UpdatedAt = s.now()
	return s.repo.UpdatePayment(ctx, p)
}

func (s *service) GetMyPayment(ctx context.Context, claims *jwtadapter.AccessClaims, orderRef, paymentID string) (*Payment, error) {
	ord, err := s.orders.GetMyOrderByRef(ctx, claims, orderRef)
	if err != nil {
		return nil, err
	}
	p, err := s.repo.GetPaymentByID(ctx, paymentID)
	if errors.Is(err, errs.ErrInvalidID) {
		return nil, errs.ErrDocumentNotFound
	}
	if err != nil {
		return nil, err
	}
	if p.OrderID != ord.ID {
		return nil, fmt.Errorf("payment %q of another order: %w", paymentID, errs.ErrDocumentNotFound)
	}
	return p, nil
}

func (s *service) HandleWebhook(ctx context.Context, provider ProviderEnum, r *http.Request) error {
	gw, ok := s.gateways[provider]
	if !ok {
		return errs.ErrDocumentNotFound
	}
	ev, err := gw.VerifyWebhook(r)
	if err != nil {
		return err
	}
	l := logger.FromCtx(ctx).With(zap.String("provider", string(provider)),
		zap.String("payment", ev.MerchantRef), zap.String("provider_ref", ev.ProviderRef))
	if ev.Status == interfaces.GatewayIgnored {
		return nil
	}
	if ev.MerchantRef == "" {
		l.Warn("payment webhook without our reference")
		return nil
	}

	p, err := s.repo.GetPaymentByID(ctx, ev.MerchantRef)
	if errors.Is(err, errs.ErrDocumentNotFound) || errors.Is(err, errs.ErrInvalidID) {
		// Not ours (e.g. another app on the same account): acknowledge it
		// so the provider stops retrying.
		l.Warn("payment webhook for an unknown payment")
		return nil
	}
	if err != nil {
		return err
	}
	if p.Provider != provider {
		l.Warn("payment webhook from another provider than the payment's")
		return nil
	}

	unlock := s.locks.lock(p.OrderID)
	defer unlock()
	// Read again: a concurrent webhook may have just changed it.
	if p, err = s.repo.GetPaymentByID(ctx, p.ID); err != nil {
		return err
	}
	if p.SessionRef != "" && ev.SessionRef != p.SessionRef {
		l.Warn("payment webhook for another checkout", zap.String("session", ev.SessionRef))
		return nil
	}

	raw := string(ev.Raw)
	if len(raw) > maxRawLen {
		raw = raw[:maxRawLen]
	}

	switch ev.Status {
	case interfaces.GatewaySucceeded:
		return s.applySuccess(ctx, l, p, ev, raw)
	case interfaces.GatewayFailed:
		if p.Status != StatusPending {
			return nil
		}
		p.Status = StatusFailed
		p.FailureReason = ev.FailureReason
		if p.FailureReason == "" {
			p.FailureReason = "The payment didn't go through."
		}
	case interfaces.GatewayPending:
		if p.Status != StatusPending {
			return nil
		}
	default:
		return nil
	}
	p.Raw = raw
	p.UpdatedAt = s.now()
	_, err = s.repo.UpdatePayment(ctx, p)
	return err
}

// applySuccess marks the payment succeeded and records it on its order;
// money the order can't take goes back.
func (s *service) applySuccess(ctx context.Context, l *zap.Logger, p *Payment, ev *interfaces.GatewayEvent, raw string) error {
	if ev.AmountCents != toCents(p.Amount) || !strings.EqualFold(ev.Currency, p.Currency) {
		l.Error("online payment amount doesn't match: needs staff",
			zap.Int64("paid_cents", ev.AmountCents), zap.String("currency", ev.Currency), zap.Float64("expected", p.Amount))
		if p.Status == StatusPending {
			p.Status = StatusFailed
			p.FailureReason = "The paid amount doesn't match the order."
			p.ProviderRef = ev.ProviderRef
			p.Raw = raw
			p.UpdatedAt = s.now()
			_, err := s.repo.UpdatePayment(ctx, p)
			return err
		}
		return nil
	}

	if p.Status == StatusRefunded {
		return nil
	}
	save := p.Status == StatusPending || p.Status == StatusFailed
	if save {
		p.Status = StatusSucceeded
		p.ProviderRef = ev.ProviderRef
		p.FailureReason = ""
		p.PaidAt = s.now()
		p.Raw = raw
		p.UpdatedAt = p.PaidAt
	}

	// The payment is marked succeeded only together with the order taking
	// it. Recording is idempotent, so a webhook retried after a failure
	// completes it.
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if save {
			updated, err := s.repo.UpdatePayment(ctx, p)
			if err != nil {
				return err
			}
			p = updated
		}
		_, err := s.orders.RecordOnlinePayment(ctx, &order.OnlinePayment{
			OrderID:   p.OrderID,
			PaymentID: p.ID,
			Provider:  string(p.Provider),
			Purpose:   p.Purpose,
			Amount:    p.Amount,
			At:        p.PaidAt,
		})
		return err
	})
	switch {
	case errors.Is(err, errs.ErrDocumentAlreadyExists):
		l.Error("online payment reference already belongs to another payment")
		return nil
	case errors.Is(err, order.ErrPaymentNotApplicable):
		l.Warn("online payment for an order that can't take it: refunding it")
		ctx, cancel := context.WithTimeout(ctx, gatewayTimeout)
		defer cancel()
		if _, err := s.refundPayment(ctx, p, p.Refundable(), "The order can't take this payment"); err != nil {
			return err
		}
		// The money went back: keep the payment as paid and refunded.
		if _, err := s.repo.UpdatePayment(ctx, p); err != nil {
			logger.FromCtx(ctx).Error("saving a refund the provider made",
				zap.String("payment", p.ID), zap.Error(err))
		}
		return nil
	}
	return err
}

// refundPayment sends amount of p back through its provider and records it
// on p (the caller saves p).
func (s *service) refundPayment(ctx context.Context, p *Payment, amount float64, reason string) (*Refund, error) {
	amount = roundMoney(amount)
	if amount <= 0 {
		return nil, nil
	}
	gw, ok := s.gateways[p.Provider]
	if !ok {
		return nil, fmt.Errorf("%w: %s is off", ErrRefundFailed, p.Provider.View())
	}
	key := fmt.Sprintf("%s-refund-%d", p.ID, len(p.Refunds)+1)
	res, err := gw.Refund(ctx, interfaces.RefundRequest{
		ProviderRef:    p.ProviderRef,
		AmountCents:    toCents(amount),
		Currency:       p.Currency,
		Reason:         reason,
		IdempotencyKey: key,
	})
	if err != nil {
		logger.FromCtx(ctx).Error("refunding an online payment",
			zap.String("payment", p.ID), zap.Float64("amount", amount), zap.Error(err))
		return nil, fmt.Errorf("%w: %v", ErrRefundFailed, err)
	}
	ref := key
	if res != nil && res.ProviderRef != "" {
		ref = res.ProviderRef
	}

	rf := Refund{Amount: amount, ProviderRef: ref, At: s.now()}
	p.Refunds = append(p.Refunds, rf)
	p.RefundedAmount = roundMoney(p.RefundedAmount + amount)
	if p.RefundedAmount >= p.Amount {
		p.Status = StatusRefunded
	}
	p.UpdatedAt = rf.At
	return &rf, nil
}

func (s *service) GetOrderPayments(ctx context.Context, claims *jwtadapter.AccessClaims, orderID string) ([]Payment, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetPaymentsByOrderID(ctx, orderID)
}

func (s *service) RefundOrder(ctx context.Context, claims *jwtadapter.AccessClaims, orderID string) (*order.Order, error) {
	if claims == nil || !(claims.Role.IsAdmin() || claims.IsCraftsman()) {
		return nil, errs.ErrForbidden
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*gatewayTimeout)
	defer cancel()
	return s.refundOrder(ctx, orderID)
}

// refundOrder refunds what the order owes online, newest payment first.
func (s *service) refundOrder(ctx context.Context, orderID string) (*order.Order, error) {
	unlock := s.locks.lock(orderID)
	defer unlock()

	ord, err := s.orders.GetOrderForPayment(ctx, orderID)
	if err != nil {
		return nil, err
	}
	payments, err := s.repo.GetPaymentsByOrderID(ctx, orderID)
	if err != nil {
		return nil, err
	}

	// Refunds made before the order could record them.
	for i := range payments {
		p := &payments[i]
		if !ord.HasPayment(p.ID) {
			continue
		}
		for _, rf := range p.Refunds {
			if hasRefund(ord, rf.ProviderRef) {
				continue
			}
			if ord, err = s.orders.RecordOnlineRefund(ctx, orderID, onlineRefund(p, rf)); err != nil {
				return nil, err
			}
		}
	}

	due := ord.OnlineRefundDue()
	for i := range payments {
		p := &payments[i]
		if due <= 0 {
			break
		}
		if !p.Provider.IsOnline() || !ord.HasPayment(p.ID) {
			continue
		}
		amount := min(due, p.Refundable())
		if amount <= 0 {
			continue
		}
		rf, err := s.refundPayment(ctx, p, amount, fmt.Sprintf("Order %s was canceled", ord.RefView()))
		if err != nil {
			return ord, err
		}
		// The payment and the order record the refund together. If that
		// fails, a retry asks the provider again with the same idempotency
		// key, so the money isn't sent twice.
		ord, err = interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*order.Order, error) {
			if _, err := s.repo.UpdatePayment(ctx, p); err != nil {
				return nil, err
			}
			return s.orders.RecordOnlineRefund(ctx, orderID, onlineRefund(p, *rf))
		})
		if err != nil {
			logger.FromCtx(ctx).Error("saving a refund the provider made",
				zap.String("payment", p.ID), zap.String("refund", rf.ProviderRef), zap.Error(err))
			return nil, err
		}
		due = roundMoney(due - amount)
	}
	if due > 0 {
		return ord, fmt.Errorf("%w: %.2f left to refund", ErrRefundFailed, due)
	}
	return ord, nil
}

func hasRefund(ord *order.Order, providerRef string) bool {
	return slices.ContainsFunc(ord.Refunds, func(r order.Refund) bool {
		return r.Method == order.RefundOnline && r.ProviderRef == providerRef
	})
}

func onlineRefund(p *Payment, rf Refund) *order.Refund {
	return &order.Refund{
		Amount:      rf.Amount,
		Date:        rf.At,
		Method:      order.RefundOnline,
		Note:        "Back to the " + p.Provider.View() + " payment",
		PaymentID:   p.ID,
		ProviderRef: rf.ProviderRef,
	}
}

func (s *service) HandleEvent(ctx context.Context, e events.Event) {
	switch ev := e.(type) {
	case order.Canceled:
		if ev.Order == nil || ev.Order.OnlineRefundDue() <= 0 {
			return
		}
		id := ev.Order.ID
		l := logger.FromCtx(ctx)
		// Providers can be slow: don't hold the cancel request on them.
		s.goFn(func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*gatewayTimeout)
			defer cancel()
			if _, err := s.refundOrder(ctx, id); err != nil {
				l.Error("refunding a canceled order online", zap.String("order", id), zap.Error(err))
			}
		})
	case order.DepositReceived:
		if ev.Order != nil {
			s.recordManualDeposit(ctx, ev.Order)
		}
	}
}

// recordManualDeposit keeps a deposit staff confirmed by hand among the
// order's payments.
func (s *service) recordManualDeposit(ctx context.Context, ord *order.Order) {
	if !ord.Deposit.Required() {
		return
	}
	now := s.now()
	_, err := s.repo.CreatePayment(ctx, &Payment{
		OrderID:     ord.ID,
		OrderRef:    ord.Ref,
		Provider:    ProviderManual,
		Purpose:     order.PurposeDeposit,
		Amount:      ord.Deposit.Amount,
		Currency:    Currency,
		Status:      StatusSucceeded,
		ProviderRef: "deposit-" + ord.ID,
		PaidAt:      now,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil && !errors.Is(err, errs.ErrDocumentAlreadyExists) {
		logger.FromCtx(ctx).Error("recording a manual deposit payment", zap.String("order", ord.ID), zap.Error(err))
	}
}

func description(ord *order.Order, purpose order.PaymentPurposeEnum) string {
	if purpose == order.PurposeDeposit {
		return "Deposit for order " + ord.RefView()
	}
	return "Order " + ord.RefView()
}

func customerOf(ord *order.Order) interfaces.CheckoutCustomer {
	c := interfaces.CheckoutCustomer{Email: ord.CustomerEmail, Phone: ord.CustomerPhone}
	c.FirstName, c.LastName, _ = strings.Cut(strings.TrimSpace(ord.CustomerName), " ")
	c.LastName = strings.TrimSpace(c.LastName)
	if a := ord.ShippingAddress; a != nil {
		c.City = a.City
		c.Street = a.Street
		c.State = a.Governorate.View()
		if c.Phone == "" {
			c.Phone = a.Phone
		}
	}
	return c
}

// keyedMutex is a mutex per key.
type keyedMutex struct {
	mu sync.Mutex
	m  map[string]*keyedEntry
}

type keyedEntry struct {
	mu   sync.Mutex
	refs int
}

// lock locks key and returns its unlock.
func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*keyedEntry{}
	}
	e, ok := k.m[key]
	if !ok {
		e = &keyedEntry{}
		k.m[key] = e
	}
	e.refs++
	k.mu.Unlock()

	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		k.mu.Lock()
		if e.refs--; e.refs == 0 {
			delete(k.m, key)
		}
		k.mu.Unlock()
	}
}
