package paymob_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/omareloui/phryx/internal/adapters/payments/paymob"
	"github.com/omareloui/phryx/internal/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const hmacSecret = "hmac-secret"

const txObj = `{
	"id": 192036465, "pending": false, "amount_cents": 30000, "success": true,
	"is_auth": false, "is_capture": false, "is_standalone_payment": true,
	"is_voided": false, "is_refunded": false, "is_3d_secure": true,
	"integration_id": 4580, "has_parent_transaction": false, "error_occured": false,
	"created_at": "2026-12-24T19:23:43.471563", "currency": "EGP", "owner": 302852,
	"order": {"id": 217503754, "merchant_order_id": "pay-1"},
	"source_data": {"pan": "2346", "type": "card", "sub_type": "MasterCard"},
	"payment_key_claims": {"extra": {"payment_id": "pay-1"}},
	"data": {"message": "Approved"}
}`

func gateway(base string) *paymob.Gateway {
	return paymob.New(paymob.Config{
		SecretKey: "sk_test_x", PublicKey: "pk_test_x", HMACSecret: hmacSecret,
		IntegrationIDs: []int{4580, 4581}, BaseURL: base,
	})
}

func callback(t *testing.T, obj string, mutate func(map[string]any)) (*http.Request, string) {
	t.Helper()
	sig, err := paymob.Sign(hmacSecret, []byte(obj))
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(obj), &m))
	if mutate != nil {
		mutate(m)
	}
	body, _ := json.Marshal(map[string]any{"type": "TRANSACTION", "obj": m})
	r := httptest.NewRequest(http.MethodPost, "/webhooks/paymob?hmac="+sig, strings.NewReader(string(body)))
	return r, sig
}

func TestVerifyWebhook(t *testing.T) {
	g := gateway("")

	t.Run("a signed successful transaction", func(t *testing.T) {
		r, _ := callback(t, txObj, nil)
		ev, err := g.VerifyWebhook(r)
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewaySucceeded, ev.Status)
		assert.Equal(t, "pay-1", ev.MerchantRef)
		assert.Equal(t, "192036465", ev.ProviderRef)
		assert.Equal(t, "217503754", ev.SessionRef)
		assert.Equal(t, int64(30000), ev.AmountCents)
		assert.Equal(t, "EGP", ev.Currency)
	})

	t.Run("a tampered amount is rejected", func(t *testing.T) {
		r, _ := callback(t, txObj, func(m map[string]any) { m["amount_cents"] = 100 })
		_, err := g.VerifyWebhook(r)
		assert.ErrorIs(t, err, interfaces.ErrInvalidSignature)
	})

	t.Run("a missing or wrong hmac is rejected", func(t *testing.T) {
		r, _ := callback(t, txObj, nil)
		r.URL.RawQuery = ""
		_, err := g.VerifyWebhook(r)
		assert.ErrorIs(t, err, interfaces.ErrInvalidSignature)

		r, _ = callback(t, txObj, nil)
		r.URL.RawQuery = url.Values{"hmac": {strings.Repeat("0", 128)}}.Encode()
		_, err = g.VerifyWebhook(r)
		assert.ErrorIs(t, err, interfaces.ErrInvalidSignature)
	})

	t.Run("declined, pending and refund notices", func(t *testing.T) {
		declined := strings.Replace(txObj, `"success": true`, `"success": false`, 1)
		r, _ := callback(t, declined, nil)
		ev, err := g.VerifyWebhook(r)
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewayFailed, ev.Status)
		assert.Equal(t, "Approved", ev.FailureReason)

		pending := strings.Replace(txObj, `"pending": false`, `"pending": true`, 1)
		r, _ = callback(t, pending, nil)
		ev, err = g.VerifyWebhook(r)
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewayPending, ev.Status)

		refund := strings.Replace(txObj, `"has_parent_transaction": false`, `"has_parent_transaction": true`, 1)
		r, _ = callback(t, refund, nil)
		ev, err = g.VerifyWebhook(r)
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewayIgnored, ev.Status)
	})

	t.Run("token callbacks are ignored", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodPost, "/webhooks/paymob", strings.NewReader(`{"type":"TOKEN","obj":{}}`))
		ev, err := g.VerifyWebhook(r)
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewayIgnored, ev.Status)
	})
}

func TestCreateCheckoutAndRefund(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Token sk_test_x", r.Header.Get("Authorization"))
		b, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(b, &got))
		switch r.URL.Path {
		case "/v1/intention/":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"pi_test_1","client_secret":"egy_csk_test_1","intention_order_id":217503754}`))
		case "/api/acceptance/void_refund/refund":
			_, _ = w.Write([]byte(`{"id":192036999,"success":true,"pending":false}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := gateway(srv.URL)

	sess, err := g.CreateCheckout(context.Background(), interfaces.CheckoutRequest{
		MerchantRef: "pay-1", AmountCents: 30000, Currency: "egp", Description: "Deposit for order ABCD-1234",
		Customer:  interfaces.CheckoutCustomer{FirstName: "Mona", Email: "mona@example.com"},
		ReturnURL: "https://phryx.test/return", WebhookURL: "https://phryx.test/webhooks/paymob",
	})
	require.NoError(t, err)
	assert.Equal(t, srv.URL+"/unifiedcheckout/?clientSecret=egy_csk_test_1&publicKey=pk_test_x", sess.RedirectURL)
	assert.Equal(t, "217503754", sess.SessionRef)
	assert.EqualValues(t, 30000, got["amount"])
	assert.Equal(t, "EGP", got["currency"])
	assert.Equal(t, "pay-1", got["special_reference"])
	assert.Equal(t, []any{4580.0, 4581.0}, got["payment_methods"])
	billing := got["billing_data"].(map[string]any)
	assert.Equal(t, "NA", billing["last_name"])
	assert.Equal(t, "NA", billing["phone_number"])

	res, err := g.Refund(context.Background(), interfaces.RefundRequest{ProviderRef: "192036465", AmountCents: 15000})
	require.NoError(t, err)
	assert.Equal(t, "192036999", res.ProviderRef)
	assert.EqualValues(t, 192036465, got["transaction_id"])
	assert.EqualValues(t, 15000, got["amount_cents"])
}
