package payment_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/client"
	client_mock "github.com/omareloui/odinls/internal/application/core/client/mocks"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
	order_mock "github.com/omareloui/odinls/internal/application/core/order/mocks"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/interfaces/txtest"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

const (
	orderID  = "01J00000000000000000000006"
	clientID = "01J00000000000000000000014"
	ref      = "ABCD1234"
	baseURL  = "https://odin.test"
)

var (
	customerClaims = &jwtadapter.AccessClaims{ID: "u", Role: user.NoAuthority}
	adminClaims    = &jwtadapter.AccessClaims{ID: "a", Role: user.Admin}
)

// memPayments is an in-memory PaymentRepository with the provider ref
// uniqueness of the Mongo one.
type memPayments struct {
	mu sync.Mutex
	m  map[string]payment.Payment
}

func (r *memPayments) CreatePayment(ctx context.Context, p *payment.Payment) (*payment.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refTaken(p) {
		return nil, errs.ErrDocumentAlreadyExists
	}
	c := *p
	c.ID = primitive.NewObjectID().Hex()
	r.m[c.ID] = c
	return &c, nil
}

func (r *memPayments) refTaken(p *payment.Payment) bool {
	for id, q := range r.m {
		if id != p.ID && p.ProviderRef != "" && q.Provider == p.Provider && q.ProviderRef == p.ProviderRef {
			return true
		}
	}
	return false
}

func (r *memPayments) GetPaymentByID(ctx context.Context, id string) (*payment.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.m[id]
	if !ok {
		return nil, errs.ErrDocumentNotFound
	}
	return &p, nil
}

func (r *memPayments) GetPaymentsByOrderID(ctx context.Context, orderID string) ([]payment.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []payment.Payment{}
	for _, p := range r.m {
		if p.OrderID == orderID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *memPayments) UpdatePayment(ctx context.Context, p *payment.Payment) (*payment.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refTaken(p) {
		return nil, errs.ErrDocumentAlreadyExists
	}
	r.m[p.ID] = *p
	c := *p
	return &c, nil
}

func (r *memPayments) only(t *testing.T) payment.Payment {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	require.Len(t, r.m, 1)
	for _, p := range r.m {
		return p
	}
	return payment.Payment{}
}

// memOrders keeps one order; other repository calls fail the test.
type memOrders struct {
	*order_mock.MockOrderRepository
	mu  sync.Mutex
	ord order.Order
}

func (r *memOrders) GetOrderByID(ctx context.Context, id string, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id != r.ord.ID {
		return nil, errs.ErrDocumentNotFound
	}
	c := r.ord
	return &c, nil
}

func (r *memOrders) GetOrderByRef(ctx context.Context, ref string, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
	return r.GetOrderByID(ctx, orderID)
}

func (r *memOrders) UpdateOrderByID(ctx context.Context, id string, o *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ord = *o
	c := *o
	return &c, nil
}

func (r *memOrders) get(ctx context.Context) *order.Order {
	o, _ := r.GetOrderByID(ctx, orderID)
	return o
}

// fakeGateway hands out checkout pages, returns the next webhook event and
// records refunds.
type fakeGateway struct {
	mu        sync.Mutex
	checkouts []interfaces.CheckoutRequest
	event     *interfaces.GatewayEvent
	eventErr  error
	refunds   []interfaces.RefundRequest
	refundErr error
	startErr  error
}

func (g *fakeGateway) CreateCheckout(_ context.Context, req interfaces.CheckoutRequest) (*interfaces.CheckoutSession, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.startErr != nil {
		return nil, g.startErr
	}
	g.checkouts = append(g.checkouts, req)
	return &interfaces.CheckoutSession{RedirectURL: "https://pay.test/" + req.MerchantRef, SessionRef: "sess-" + req.MerchantRef}, nil
}

func (g *fakeGateway) VerifyWebhook(*http.Request) (*interfaces.GatewayEvent, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.eventErr != nil {
		return nil, g.eventErr
	}
	e := *g.event
	return &e, nil
}

func (g *fakeGateway) Refund(_ context.Context, req interfaces.RefundRequest) (*interfaces.RefundResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.refundErr != nil {
		return nil, g.refundErr
	}
	g.refunds = append(g.refunds, req)
	return &interfaces.RefundResult{ProviderRef: "rf-" + req.IdempotencyKey}, nil
}

type env struct {
	payments *memPayments
	orders   *memOrders
	gw       *fakeGateway
	events   *events.Recorder
	tx       *txtest.Tx
	orderSvc order.OrderService
	svc      payment.PaymentService
}

// newEnv wires the payment service to a real order service holding one
// storefront order: 600 EGP, 300 deposit awaited.
func newEnv(t *testing.T) *env {
	e := &env{
		payments: &memPayments{m: map[string]payment.Payment{}},
		orders: &memOrders{MockOrderRepository: order_mock.NewMockOrderRepository(t), ord: order.Order{
			ID: orderID, Ref: ref, ClientID: clientID, CustomerName: "Mona Adel", CustomerEmail: "mona@example.com",
			Status: order.StatusPendingConfirmation, Source: order.SourceStorefront,
			Items: []order.Item{{ID: "01J00000000000000000000020", Quantity: 2, Snapshot: order.ItemSnapshot{
				ProductName: "Minimal Wallet", Category: product.Bags, VariantName: "Black", Price: 300,
			}}},
			Timeline: order.Timeline{IssuanceDate: time.Now().Add(-time.Hour)},
			Deposit:  order.Deposit{Percent: 50, Amount: 300, Status: order.DepositAwaiting},
		}},
		gw:     &fakeGateway{},
		events: &events.Recorder{},
		tx:     &txtest.Tx{},
	}
	clients := client_mock.NewMockClientService(t)
	clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(&client.Client{ID: clientID}, nil).Maybe()

	e.orderSvc = order.NewOrderService(e.orders, e.tx, nil, nil, formmap.NewValidator(), conformadaptor.NewSanitizer(),
		order.StorefrontDeps{Clients: clients, Events: e.events})
	e.svc = payment.NewPaymentService(e.payments, e.tx, payment.Deps{
		Orders:   e.orderSvc,
		BaseURL:  baseURL + "/",
		Gateways: map[payment.ProviderEnum]interfaces.PaymentGateway{payment.ProviderPaymob: e.gw},
		Go:       func(f func()) { f() },
	})
	return e
}

// paid is the event of p paid in full.
func paid(p *payment.Payment) *interfaces.GatewayEvent {
	return &interfaces.GatewayEvent{
		Status: interfaces.GatewaySucceeded, MerchantRef: p.ID, ProviderRef: "tx-1",
		SessionRef: p.SessionRef, AmountCents: int64(p.Amount * 100), Currency: "EGP", Raw: []byte(`{}`),
	}
}

func (e *env) webhook(t *testing.T, ev *interfaces.GatewayEvent) error {
	t.Helper()
	e.gw.event = ev
	r := httptest.NewRequest(http.MethodPost, "/webhooks/paymob", strings.NewReader("{}"))
	return e.svc.HandleWebhook(t.Context(), payment.ProviderPaymob, r)
}

func (e *env) start(t *testing.T, purpose order.PaymentPurposeEnum) *payment.Payment {
	t.Helper()
	p, err := e.svc.StartMyPayment(t.Context(), customerClaims, ref, payment.ProviderPaymob, purpose)
	require.NoError(t, err)
	return p
}

func TestStartMyPayment(t *testing.T) {
	t.Run("starts a pending payment at the provider", func(t *testing.T) {
		e := newEnv(t)
		assert.Equal(t, []payment.ProviderEnum{payment.ProviderPaymob}, e.svc.Providers(t.Context()))

		p := e.start(t, order.PurposeDeposit)
		assert.Equal(t, payment.StatusPending, p.Status)
		assert.Equal(t, 300.0, p.Amount)
		assert.Equal(t, "https://pay.test/"+p.ID, p.RedirectURL)

		require.Len(t, e.gw.checkouts, 1)
		req := e.gw.checkouts[0]
		assert.Equal(t, int64(30000), req.AmountCents)
		assert.Equal(t, "EGP", req.Currency)
		assert.Equal(t, baseURL+"/account/orders/ABCD1234/payments/"+p.ID, req.ReturnURL)
		assert.Equal(t, baseURL+"/webhooks/paymob", req.WebhookURL)
		assert.Equal(t, "Mona", req.Customer.FirstName)
		assert.Equal(t, "Adel", req.Customer.LastName)
	})

	t.Run("a second click reuses the pending payment", func(t *testing.T) {
		e := newEnv(t)
		first := e.start(t, order.PurposeFull)
		again := e.start(t, order.PurposeFull)
		assert.Equal(t, first.ID, again.ID)
		assert.Len(t, e.gw.checkouts, 1)
		assert.Equal(t, 600.0, first.Amount)
	})

	t.Run("refuses what the order can't take", func(t *testing.T) {
		e := newEnv(t)
		e.orders.ord.Deposit.Status = order.DepositProofSubmitted
		_, err := e.svc.StartMyPayment(t.Context(), customerClaims, ref, payment.ProviderPaymob, order.PurposeDeposit)
		assert.ErrorIs(t, err, payment.ErrNotPayable)

		_, err = e.svc.StartMyPayment(t.Context(), customerClaims, ref, payment.ProviderStripe, order.PurposeFull)
		assert.ErrorIs(t, err, payment.ErrUnavailable)

		_, err = e.svc.StartMyPayment(t.Context(), nil, ref, payment.ProviderPaymob, order.PurposeFull)
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("a provider error fails the payment", func(t *testing.T) {
		e := newEnv(t)
		e.gw.startErr = errors.New("boom")
		_, err := e.svc.StartMyPayment(t.Context(), customerClaims, ref, payment.ProviderPaymob, order.PurposeDeposit)
		assert.ErrorIs(t, err, payment.ErrGateway)
		assert.Equal(t, payment.StatusFailed, e.payments.only(t).Status)
	})
}

func TestHandleWebhook(t *testing.T) {
	t.Run("a paid deposit confirms the order, once", func(t *testing.T) {
		e := newEnv(t)
		p := e.start(t, order.PurposeDeposit)

		require.NoError(t, e.webhook(t, paid(p)))
		require.NoError(t, e.webhook(t, paid(p)), "duplicate webhook")

		got := e.payments.only(t)
		assert.Equal(t, payment.StatusSucceeded, got.Status)
		assert.Equal(t, "tx-1", got.ProviderRef)
		ord := e.orders.get(t.Context())
		assert.Equal(t, order.DepositConfirmed, ord.Deposit.Status)
		assert.Equal(t, order.StatusConfirmed, ord.Status)
		assert.Len(t, ord.ReceivedAmounts, 1, "the duplicate didn't pay twice")
		assert.Len(t, e.events.Events(), 1)

		mine, err := e.svc.GetMyPayment(t.Context(), customerClaims, ref, p.ID)
		require.NoError(t, err)
		assert.Equal(t, payment.StatusSucceeded, mine.Status)
	})

	t.Run("a tampered webhook changes nothing", func(t *testing.T) {
		e := newEnv(t)
		e.start(t, order.PurposeDeposit)
		e.gw.eventErr = interfaces.ErrInvalidSignature
		err := e.webhook(t, nil)
		assert.ErrorIs(t, err, interfaces.ErrInvalidSignature)
		assert.Equal(t, payment.StatusPending, e.payments.only(t).Status)
		assert.Empty(t, e.orders.get(t.Context()).ReceivedAmounts)
	})

	t.Run("a wrong amount or another checkout isn't credited", func(t *testing.T) {
		e := newEnv(t)
		p := e.start(t, order.PurposeDeposit)

		other := paid(p)
		other.SessionRef = "sess-someone-else"
		require.NoError(t, e.webhook(t, other))
		assert.Equal(t, payment.StatusPending, e.payments.only(t).Status)

		short := paid(p)
		short.AmountCents = 100
		require.NoError(t, e.webhook(t, short))
		assert.Equal(t, payment.StatusFailed, e.payments.only(t).Status)
		assert.Empty(t, e.orders.get(t.Context()).ReceivedAmounts)
	})

	t.Run("a declined payment fails", func(t *testing.T) {
		e := newEnv(t)
		p := e.start(t, order.PurposeDeposit)
		ev := paid(p)
		ev.Status, ev.FailureReason = interfaces.GatewayFailed, "Insufficient funds"
		require.NoError(t, e.webhook(t, ev))
		got := e.payments.only(t)
		assert.Equal(t, payment.StatusFailed, got.Status)
		assert.Equal(t, "Insufficient funds", got.FailureReason)
		assert.Equal(t, order.DepositAwaiting, e.orders.get(t.Context()).Deposit.Status)
	})

	t.Run("money for a canceled order goes back", func(t *testing.T) {
		e := newEnv(t)
		p := e.start(t, order.PurposeDeposit)
		_, err := e.orderSvc.CancelMyOrder(t.Context(), customerClaims, ref, "")
		require.NoError(t, err)

		require.NoError(t, e.webhook(t, paid(p)))
		got := e.payments.only(t)
		assert.Equal(t, payment.StatusRefunded, got.Status)
		require.Len(t, e.gw.refunds, 1)
		assert.Equal(t, int64(30000), e.gw.refunds[0].AmountCents)
		assert.Equal(t, "tx-1", e.gw.refunds[0].ProviderRef)
		assert.Empty(t, e.orders.get(t.Context()).ReceivedAmounts)
	})
}

// cancelAndRefund cancels the order as staff and hands the event to the
// payment service, like the application's event bus does.
func (e *env) cancelAndRefund(t *testing.T) *order.Order {
	t.Helper()
	ord, err := e.orderSvc.CancelOrder(t.Context(), adminClaims, orderID, "out of leather")
	require.NoError(t, err)
	e.svc.HandleEvent(t.Context(), order.Canceled{Order: ord})
	return e.orders.get(t.Context())
}

func TestRefundsOnCancel(t *testing.T) {
	t.Run("an online deposit is refunded in full", func(t *testing.T) {
		e := newEnv(t)
		require.NoError(t, e.webhook(t, paid(e.start(t, order.PurposeDeposit))))

		ord := e.cancelAndRefund(t)
		require.Len(t, e.gw.refunds, 1)
		assert.Equal(t, int64(30000), e.gw.refunds[0].AmountCents)
		assert.Equal(t, order.DepositRefunded, ord.Deposit.Status)
		require.Len(t, ord.Refunds, 1)
		assert.Equal(t, order.RefundOnline, ord.Refunds[0].Method)
		assert.Zero(t, ord.OnlineRefundDue())
		assert.Equal(t, payment.StatusRefunded, e.payments.only(t).Status)
	})

	t.Run("committed materials keep the deposit of a full payment", func(t *testing.T) {
		e := newEnv(t)
		require.NoError(t, e.webhook(t, paid(e.start(t, order.PurposeFull))))
		e.orders.ord.MaterialsCommittedAt = time.Now()

		ord := e.cancelAndRefund(t)
		require.Len(t, e.gw.refunds, 1)
		assert.Equal(t, int64(30000), e.gw.refunds[0].AmountCents, "600 paid, 300 deposit kept")
		assert.Equal(t, order.DepositForfeited, ord.Deposit.Status)
		got := e.payments.only(t)
		assert.Equal(t, payment.StatusSucceeded, got.Status, "partly refunded")
		assert.Equal(t, 300.0, got.RefundedAmount)
	})

	t.Run("a failed refund can be retried by staff", func(t *testing.T) {
		e := newEnv(t)
		require.NoError(t, e.webhook(t, paid(e.start(t, order.PurposeDeposit))))
		e.gw.refundErr = errors.New("provider down")

		ord := e.cancelAndRefund(t)
		assert.Equal(t, 300.0, ord.OnlineRefundDue())

		_, err := e.svc.RefundOrder(t.Context(), customerClaims, orderID)
		assert.ErrorIs(t, err, errs.ErrForbidden)

		e.gw.refundErr = nil
		ord, err = e.svc.RefundOrder(t.Context(), adminClaims, orderID)
		require.NoError(t, err)
		assert.Zero(t, ord.OnlineRefundDue())
		assert.Equal(t, order.DepositRefunded, ord.Deposit.Status)

		// Nothing left: a second retry refunds nothing.
		_, err = e.svc.RefundOrder(t.Context(), adminClaims, orderID)
		require.NoError(t, err)
		assert.Len(t, e.gw.refunds, 1)
	})
}

func TestManualDepositIsRecorded(t *testing.T) {
	e := newEnv(t)
	ord := e.orders.get(t.Context())
	ord.Deposit.Status = order.DepositConfirmed
	e.svc.HandleEvent(t.Context(), order.DepositReceived{Order: ord})
	e.svc.HandleEvent(t.Context(), order.DepositReceived{Order: ord})

	got := e.payments.only(t)
	assert.Equal(t, payment.ProviderManual, got.Provider)
	assert.Equal(t, payment.StatusSucceeded, got.Status)
	assert.Equal(t, 300.0, got.Amount)
}
