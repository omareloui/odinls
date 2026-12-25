package fawry_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/omareloui/phryx/internal/adapters/payments/fawry"
	"github.com/omareloui/phryx/internal/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	merchant  = "1tSa6uxz2nTwlaAmt38enA=="
	secureKey = "secure-key"
)

const notice = `{
	"requestId": "c72827d084ea4b88949d91dd2db4996e", "fawryRefNumber": "970177",
	"merchantRefNumber": "pay-1", "customerMobile": "01234567891",
	"paymentAmount": 600.00, "orderAmount": 600.00, "fawryFees": 0.0,
	"orderStatus": "PAID", "paymentMethod": "PayAtFawry",
	"paymentRefrenceNumber": "1234567"
}`

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func signed(t *testing.T, body string) string {
	t.Helper()
	b, err := fawry.SignNotification(secureKey, []byte(body))
	require.NoError(t, err)
	return string(b)
}

func TestVerifyWebhook(t *testing.T) {
	g := fawry.New(fawry.Config{MerchantCode: merchant, SecureKey: secureKey, Sandbox: true})
	verify := func(body string) (*interfaces.GatewayEvent, error) {
		return g.VerifyWebhook(httptest.NewRequest(http.MethodPost, "/webhooks/fawry", strings.NewReader(body)))
	}

	t.Run("matches Fawry's documented signature", func(t *testing.T) {
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(signed(t, notice)), &m))
		assert.Equal(t, sha("970177"+"pay-1"+"600.00"+"600.00"+"PAID"+"PayAtFawry"+"1234567"+secureKey), m["messageSignature"])
	})

	t.Run("a paid order", func(t *testing.T) {
		ev, err := verify(signed(t, notice))
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewaySucceeded, ev.Status)
		assert.Equal(t, "pay-1", ev.MerchantRef)
		assert.Equal(t, "970177", ev.ProviderRef)
		assert.Equal(t, int64(60000), ev.AmountCents)
	})

	t.Run("tampering breaks the signature", func(t *testing.T) {
		body := strings.Replace(signed(t, notice), `"merchantRefNumber":"pay-1"`, `"merchantRefNumber":"pay-2"`, 1)
		_, err := verify(body)
		assert.ErrorIs(t, err, interfaces.ErrInvalidSignature)

		_, err = verify(notice)
		assert.ErrorIs(t, err, interfaces.ErrInvalidSignature, "unsigned")
	})

	t.Run("unpaid and expired orders", func(t *testing.T) {
		ev, err := verify(signed(t, strings.Replace(notice, `"PAID"`, `"UNPAID"`, 1)))
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewayPending, ev.Status)

		ev, err = verify(signed(t, strings.Replace(notice, `"PAID"`, `"EXPIRED"`, 1)))
		require.NoError(t, err)
		assert.Equal(t, interfaces.GatewayFailed, ev.Status)
	})
}

func TestCreateCheckoutAndRefund(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(b, &got))
		switch r.URL.Path {
		case "/fawrypay-api/api/payments/init":
			_, _ = w.Write([]byte("https://atfawry.fawrystaging.com/atfawry/plugin/?token=abc"))
		case "/ECommerceWeb/Fawry/payments/refund":
			_, _ = w.Write([]byte(`{"type":"ResponseDataModel","statusCode":200,"statusDescription":"Operation done successfully"}`))
		}
	}))
	defer srv.Close()
	g := fawry.New(fawry.Config{MerchantCode: merchant, SecureKey: secureKey, BaseURL: srv.URL})

	sess, err := g.CreateCheckout(context.Background(), interfaces.CheckoutRequest{
		MerchantRef: "pay-1", AmountCents: 30050, Currency: "EGP", Description: "Order ABCD-1234",
		ReturnURL: "https://phryx.test/return", WebhookURL: "https://phryx.test/webhooks/fawry",
	})
	require.NoError(t, err)
	assert.Equal(t, "https://atfawry.fawrystaging.com/atfawry/plugin/?token=abc", sess.RedirectURL)
	assert.Equal(t, sha(merchant+"pay-1"+""+"https://phryx.test/return"+"pay-1"+"1"+"300.50"+secureKey), got["signature"])
	item := got["chargeItems"].([]any)[0].(map[string]any)
	assert.Equal(t, 300.5, item["price"])

	res, err := g.Refund(context.Background(), interfaces.RefundRequest{
		ProviderRef: "970177", AmountCents: 30000, Reason: "canceled", IdempotencyKey: "pay-1-refund-1",
	})
	require.NoError(t, err)
	assert.Equal(t, "pay-1-refund-1", res.ProviderRef)
	assert.Equal(t, sha(merchant+"970177"+"300.00"+"canceled"+secureKey), got["signature"])
}
