package stripe_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/omareloui/phryx/internal/adapters/payments/stripe"
	"github.com/omareloui/phryx/internal/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const whsec = "whsec_test"

var now = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

const completed = `{"id":"evt_1","type":"checkout.session.completed","data":{"object":{
	"id":"cs_test_1","client_reference_id":"pay-1","payment_intent":"pi_1",
	"payment_status":"paid","amount_total":30000,"currency":"egp"}}}`

func gateway(base string) *stripe.Gateway {
	return stripe.New(stripe.Config{SecretKey: "sk_test_x", WebhookSecret: whsec, BaseURL: base, Now: func() time.Time { return now }})
}

func request(body, sig string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", strings.NewReader(body))
	r.Header.Set("Stripe-Signature", sig)
	return r
}

func TestVerifyWebhook(t *testing.T) {
	g := gateway("")

	t.Run("a paid checkout session", func(t *testing.T) {
		ev, err := g.VerifyWebhook(request(completed, stripe.Sign(whsec, now, []byte(completed))))
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewaySucceeded, ev.Status)
		assert.Equal(t, "pay-1", ev.MerchantRef)
		assert.Equal(t, "pi_1", ev.ProviderRef)
		assert.Equal(t, "cs_test_1", ev.SessionRef)
		assert.Equal(t, int64(30000), ev.AmountCents)
		assert.Equal(t, "EGP", ev.Currency)
	})

	t.Run("tampered, wrongly signed or stale webhooks are rejected", func(t *testing.T) {
		sig := stripe.Sign(whsec, now, []byte(completed))
		tampered := strings.Replace(completed, "30000", "100", 1)
		for name, r := range map[string]*http.Request{
			"tampered":     request(tampered, sig),
			"other secret": request(completed, stripe.Sign("whsec_other", now, []byte(completed))),
			"stale":        request(completed, stripe.Sign(whsec, now.Add(-10*time.Minute), []byte(completed))),
			"no header":    request(completed, ""),
		} {
			_, err := g.VerifyWebhook(r)
			assert.ErrorIs(t, err, interfaces.ErrInvalidSignature, name)
		}
	})

	t.Run("expired sessions fail, other events are ignored", func(t *testing.T) {
		expired := strings.Replace(completed, "checkout.session.completed", "checkout.session.expired", 1)
		ev, err := g.VerifyWebhook(request(expired, stripe.Sign(whsec, now, []byte(expired))))
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewayFailed, ev.Status)

		other := `{"id":"evt_2","type":"charge.refunded","data":{"object":{}}}`
		ev, err = g.VerifyWebhook(request(other, stripe.Sign(whsec, now, []byte(other))))
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewayIgnored, ev.Status)
	})
}

func TestCreateCheckoutAndRefund(t *testing.T) {
	var form url.Values
	var idem string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer sk_test_x", r.Header.Get("Authorization"))
		idem = r.Header.Get("Idempotency-Key")
		b, _ := io.ReadAll(r.Body)
		form, _ = url.ParseQuery(string(b))
		switch r.URL.Path {
		case "/v1/checkout/sessions":
			_, _ = w.Write([]byte(`{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`))
		case "/v1/refunds":
			_, _ = w.Write([]byte(`{"id":"re_1","status":"succeeded"}`))
		}
	}))
	defer srv.Close()
	g := gateway(srv.URL)

	sess, err := g.CreateCheckout(context.Background(), interfaces.CheckoutRequest{
		MerchantRef: "pay-1", AmountCents: 30000, Currency: "EGP", Description: "Order ABCD-1234",
		Customer:  interfaces.CheckoutCustomer{Email: "mona@example.com"},
		ReturnURL: "https://phryx.test/return", CancelURL: "https://phryx.test/cancel",
	})
	require.NoError(t, err)
	assert.Equal(t, "https://checkout.stripe.com/c/pay/cs_test_1", sess.RedirectURL)
	assert.Equal(t, "cs_test_1", sess.SessionRef)
	assert.Equal(t, "checkout-pay-1", idem)
	assert.Equal(t, "egp", form.Get("line_items[0][price_data][currency]"))
	assert.Equal(t, "30000", form.Get("line_items[0][price_data][unit_amount]"))
	assert.Equal(t, "pay-1", form.Get("client_reference_id"))
	assert.Equal(t, "https://phryx.test/cancel", form.Get("cancel_url"))

	res, err := g.Refund(context.Background(), interfaces.RefundRequest{ProviderRef: "pi_1", AmountCents: 15000, IdempotencyKey: "pay-1-refund-1"})
	require.NoError(t, err)
	assert.Equal(t, "re_1", res.ProviderRef)
	assert.Equal(t, "pi_1", form.Get("payment_intent"))
	assert.Equal(t, "15000", form.Get("amount"))
	assert.Equal(t, "pay-1-refund-1", idem)
}
