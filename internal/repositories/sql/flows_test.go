package sql

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-playground/validator/v10/non-standard/validators"
	"github.com/omareloui/formmap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	application "github.com/omareloui/odinls/internal/application/core"
	"github.com/omareloui/odinls/internal/application/core/cart"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/customrequest"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/interfaces"
	repository "github.com/omareloui/odinls/internal/repositories"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
)

// These tests run the real services on the real repository, to check that
// what a flow writes is committed or rolled back as a whole.

var errBoom = errors.New("boom")

// faultRepo fails the methods it's told to, after the ones before them in a
// flow have written.
type faultRepo struct {
	repository.Repository
	createOrder, updateOrder, updateRequest error
}

func (f *faultRepo) CreateOrder(ctx context.Context, o *order.Order, opts ...order.RetrieveOptsFunc) (*order.Order, error) {
	if f.createOrder != nil {
		return nil, f.createOrder
	}
	return f.Repository.CreateOrder(ctx, o, opts...)
}

func (f *faultRepo) UpdateOrderByID(ctx context.Context, id string, o *order.Order, opts ...order.RetrieveOptsFunc) (*order.Order, error) {
	if f.updateOrder != nil {
		return nil, f.updateOrder
	}
	return f.Repository.UpdateOrderByID(ctx, id, o, opts...)
}

func (f *faultRepo) UpdateRequest(ctx context.Context, r *customrequest.CustomRequest, prev time.Time) (*customrequest.CustomRequest, error) {
	if f.updateRequest != nil {
		return nil, f.updateRequest
	}
	return f.Repository.UpdateRequest(ctx, r, prev)
}

// webhookGateway answers every webhook with ev.
type webhookGateway struct{ ev *interfaces.GatewayEvent }

func (g *webhookGateway) CreateCheckout(context.Context, interfaces.CheckoutRequest) (*interfaces.CheckoutSession, error) {
	return &interfaces.CheckoutSession{RedirectURL: "https://pay.test/s", SessionRef: "sess-1"}, nil
}

func (g *webhookGateway) VerifyWebhook(*http.Request) (*interfaces.GatewayEvent, error) {
	return g.ev, nil
}

func (g *webhookGateway) Refund(context.Context, interfaces.RefundRequest) (*interfaces.RefundResult, error) {
	return &interfaces.RefundResult{ProviderRef: "rf-1"}, nil
}

type flowEnv struct {
	*testRepo
	fault  *faultRepo
	app    *application.Application
	events *events.Recorder
	gw     *webhookGateway
}

func newFlowEnv(t *testing.T) *flowEnv {
	t.Helper()
	tr := newTestRepo(t)
	e := &flowEnv{
		testRepo: tr,
		fault:    &faultRepo{Repository: tr.repo},
		events:   &events.Recorder{},
		gw:       &webhookGateway{},
	}
	v := formmap.NewValidator()
	_ = v.RegisterValidation("not_blank", validators.NotBlank)
	_ = v.RegisterValidation("ulid", ids.Validate)
	e.app = application.NewApplication(e.fault, tr.db, v, conformadaptor.NewSanitizer(), nil, nil, nil, application.Options{
		Payments: application.PaymentOptions{
			Gateways: map[payment.ProviderEnum]interfaces.PaymentGateway{payment.ProviderPaymob: e.gw},
			BaseURL:  "https://shop.test",
		},
	})
	e.app.Events.Subscribe(e.events.Publish)

	_, err := tr.UpsertStoreSettings(tr.ctx, &settings.StoreSettings{ID: settings.StoreDocID, PickupEnabled: true, Address: "12 Atelier St"})
	require.NoError(t, err)
	return e
}

// customer is a signed-up user with their client.
func (e *flowEnv) customer() (*jwtadapter.AccessClaims, *client.Client) {
	u := e.user()
	cli := e.client(func(c *client.Client) { c.UserID = u.ID })
	return &jwtadapter.AccessClaims{ID: u.ID, Email: u.Email, Name: u.Name, Role: user.NoAuthority}, cli
}

func (e *flowEnv) orderCounter() int {
	e.t.Helper()
	n, err := sqldb.Get[int](e.ctx, e.db, `SELECT COALESCE(MAX(value), 0) FROM counters WHERE name = 'order'`)
	require.NoError(e.t, err)
	return *n
}

func (e *flowEnv) stock(variantID string) int {
	e.t.Helper()
	n, err := sqldb.Get[int](e.ctx, e.db, `SELECT stock_qty FROM product_variants WHERE id = ?`, variantID)
	require.NoError(e.t, err)
	return *n
}

func eventNames(r *events.Recorder) []string {
	var out []string
	for _, ev := range r.Events() {
		out = append(out, ev.EventName())
	}
	return out
}

func TestFlowCheckout(t *testing.T) {
	e := newFlowEnv(t)
	claims, cli := e.customer()
	prod := e.product(func(p *product.Product) {
		p.Variants = []product.Variant{variant("black", func(v *product.Variant) {
			v.StockMode, v.StockQty = product.InStock, 5
		})}
	})
	variantID := prod.Variants[0].ID
	_, err := e.SaveCart(e.ctx, &cart.Cart{UserID: claims.ID, Items: []cart.Item{{VariantID: variantID, Quantity: 2}}})
	require.NoError(t, err)
	counter := e.orderCounter()
	checkout := func() (*order.Order, error) {
		return e.app.OrderService.PlaceStorefrontOrder(e.ctx, claims, &order.CheckoutInput{
			Token: "tok-1", ShippingMethod: shipping.Pickup,
		})
	}

	t.Run("a failed insert leaves stock, counter and cart as they were", func(t *testing.T) {
		e.fault.createOrder = errBoom
		defer func() { e.fault.createOrder = nil }()

		_, err := checkout()
		require.ErrorIs(t, err, errBoom)
		assert.Equal(t, 5, e.stock(variantID))
		assert.Equal(t, counter, e.orderCounter())
		c, err := e.GetCartByUserID(e.ctx, claims.ID)
		require.NoError(t, err)
		assert.Equal(t, 2, c.Count())
		assert.Zero(t, e.count("orders"))
		assert.Empty(t, e.events.Events(), "nothing is announced")
	})

	t.Run("a placed order commits everything, then announces it", func(t *testing.T) {
		ord, err := checkout()
		require.NoError(t, err)
		assert.Equal(t, cli.ID, ord.ClientID)
		assert.Equal(t, 3, e.stock(variantID))
		assert.Equal(t, counter+1, e.orderCounter())
		_, err = e.GetCartByUserID(e.ctx, claims.ID)
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound, "the cart is cleared")
		assert.Equal(t, []string{"order.placed"}, eventNames(e.events))

		again, err := checkout()
		require.NoError(t, err)
		assert.Equal(t, ord.ID, again.ID, "a repeated submit returns the same order")
		assert.Equal(t, 3, e.stock(variantID))
	})
}

func TestFlowAcceptQuote(t *testing.T) {
	e := newFlowEnv(t)
	claims, cli := e.customer()
	req := e.request(claims.ID, cli.ID, func(r *customrequest.CustomRequest) {
		r.Status = customrequest.StatusQuoted
		r.Quote = &customrequest.Quote{Price: 900, DepositPercent: 50, LeadTimeDays: 10, QuotedAt: time.Now(), ValidUntil: time.Now().AddDate(0, 0, 7)}
	})
	accept := func() (*customrequest.CustomRequest, *order.Order, error) {
		return e.app.CustomRequestService.AcceptQuote(e.ctx, claims, req.Ref, &order.CheckoutInput{ShippingMethod: shipping.Pickup})
	}

	e.fault.updateRequest = errBoom
	_, _, err := accept()
	require.ErrorIs(t, err, errBoom)
	assert.Zero(t, e.count("orders"), "no order without the accepted request")
	got, err := e.GetRequestByID(e.ctx, req.ID)
	require.NoError(t, err)
	assert.Equal(t, customrequest.StatusQuoted, got.Status)
	assert.Empty(t, e.events.Events())

	e.fault.updateRequest = nil
	accepted, ord, err := accept()
	require.NoError(t, err)
	assert.Equal(t, customrequest.StatusAccepted, accepted.Status)
	assert.Equal(t, ord.ID, accepted.OrderID)
	assert.Equal(t, 1, e.count("orders"))
	assert.ElementsMatch(t, []string{"order.placed", "customrequest.accepted"}, eventNames(e.events))
}

func TestFlowWebhook(t *testing.T) {
	e := newFlowEnv(t)
	claims, cli := e.customer()
	ord := e.order(cli.ID, func(o *order.Order) {
		o.Source = order.SourceStorefront
		o.CustomerEmail = claims.Email
		o.Deposit = order.Deposit{Percent: 50, Amount: 50, Status: order.DepositAwaiting}
	})
	p, err := e.app.PaymentService.StartMyPayment(e.ctx, claims, ord.Ref, payment.ProviderPaymob, order.PurposeDeposit)
	require.NoError(t, err)
	e.gw.ev = &interfaces.GatewayEvent{
		Status: interfaces.GatewaySucceeded, MerchantRef: p.ID, ProviderRef: "tx-1", SessionRef: p.SessionRef,
		AmountCents: 5000, Currency: "EGP", Raw: []byte(`{}`),
	}
	webhook := func() error {
		return e.app.PaymentService.HandleWebhook(e.ctx, payment.ProviderPaymob,
			httptest.NewRequest(http.MethodPost, "/webhooks/paymob", nil))
	}

	e.fault.updateOrder = errBoom
	require.ErrorIs(t, webhook(), errBoom)
	got, err := e.GetPaymentByID(e.ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, payment.StatusPending, got.Status, "not succeeded without the order taking it")
	assert.Empty(t, eventNames(e.events))

	e.fault.updateOrder = nil
	require.NoError(t, webhook(), "the provider's retry completes it")
	got, err = e.GetPaymentByID(e.ctx, p.ID)
	require.NoError(t, err)
	assert.Equal(t, payment.StatusSucceeded, got.Status)
	o, err := e.GetOrderByID(e.ctx, ord.ID)
	require.NoError(t, err)
	assert.Equal(t, order.DepositConfirmed, o.Deposit.Status)
	assert.True(t, o.HasPayment(p.ID))
	assert.Equal(t, []string{"order.paid_online"}, eventNames(e.events))
}

func TestFlowConcurrentOrderWrites(t *testing.T) {
	e := newFlowEnv(t)
	_, cli := e.customer()
	admin := &jwtadapter.AccessClaims{ID: e.user().ID, Role: user.SuperAdmin}

	for range 10 {
		ord := e.order(cli.ID, func(o *order.Order) {
			o.Deposit = order.Deposit{Percent: 50, Amount: 50, Status: order.DepositProofSubmitted}
		})

		var wg sync.WaitGroup
		start := make(chan struct{})
		var editErr, confirmErr error
		wg.Go(func() {
			<-start
			edit := *ord
			edit.Note = "gift wrap"
			edit.ReceivedAmounts = nil
			_, editErr = e.app.OrderService.UpdateOrderByID(e.ctx, admin, ord.ID, &edit)
		})
		wg.Go(func() {
			<-start
			_, confirmErr = e.app.OrderService.ConfirmDeposit(e.ctx, admin, ord.ID)
		})
		close(start)
		wg.Wait()
		require.NoError(t, editErr)
		require.NoError(t, confirmErr)

		got, err := e.GetOrderByID(e.ctx, ord.ID)
		require.NoError(t, err)
		assert.Equal(t, "gift wrap", got.Note, "the edit is kept")
		assert.Equal(t, order.DepositConfirmed, got.Deposit.Status, "the deposit is kept")
		assert.Len(t, got.ReceivedAmounts, 1)
	}
}
