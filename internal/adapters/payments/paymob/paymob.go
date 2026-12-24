// Package paymob is the Paymob (Accept) payment gateway: Unified Checkout
// through the Intention API, HMAC-signed transaction callbacks and refunds.
package paymob

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/interfaces"
)

// DefaultBaseURL is Paymob Egypt. Test and live mode go to the same host;
// the keys decide.
const DefaultBaseURL = "https://accept.paymob.com"

const maxBody = 1 << 20

type Config struct {
	// SecretKey is the account's secret key (sk_test_... / sk_live_...).
	SecretKey string
	// PublicKey is the account's public key (pk_...).
	PublicKey string
	// HMACSecret signs the transaction callbacks.
	HMACSecret string
	// IntegrationIDs are the payment methods offered (card, wallet, ...).
	IntegrationIDs []int
	// BaseURL defaults to DefaultBaseURL.
	BaseURL string
	Client  *http.Client
}

func (c Config) Enabled() bool {
	return c.SecretKey != "" && c.PublicKey != "" && c.HMACSecret != "" && len(c.IntegrationIDs) > 0
}

type Gateway struct {
	cfg    Config
	base   string
	client *http.Client
}

func New(cfg Config) *Gateway {
	g := &Gateway{cfg: cfg, base: strings.TrimRight(cfg.BaseURL, "/"), client: cfg.Client}
	if g.base == "" {
		g.base = DefaultBaseURL
	}
	if g.client == nil {
		g.client = &http.Client{Timeout: 30 * time.Second}
	}
	return g
}

var _ interfaces.PaymentGateway = (*Gateway)(nil)

type billingData struct {
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	Email       string `json:"email"`
	PhoneNumber string `json:"phone_number"`
	Apartment   string `json:"apartment"`
	Floor       string `json:"floor"`
	Building    string `json:"building"`
	Street      string `json:"street"`
	City        string `json:"city"`
	State       string `json:"state"`
	Country     string `json:"country"`
}

type intentionItem struct {
	Name        string `json:"name"`
	Amount      int64  `json:"amount"`
	Description string `json:"description"`
	Quantity    int    `json:"quantity"`
}

type intentionRequest struct {
	Amount           int64             `json:"amount"`
	Currency         string            `json:"currency"`
	PaymentMethods   []int             `json:"payment_methods"`
	Items            []intentionItem   `json:"items"`
	BillingData      billingData       `json:"billing_data"`
	SpecialReference string            `json:"special_reference"`
	NotificationURL  string            `json:"notification_url,omitempty"`
	RedirectionURL   string            `json:"redirection_url,omitempty"`
	Extras           map[string]string `json:"extras,omitempty"`
}

type intentionResponse struct {
	ID               string `json:"id"`
	ClientSecret     string `json:"client_secret"`
	IntentionOrderID int64  `json:"intention_order_id"`
	PaymentKeys      []struct {
		OrderID int64 `json:"order_id"`
	} `json:"payment_keys"`
}

// orNA fills a billing field Paymob requires but we may not know.
func orNA(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return "NA"
	}
	return s
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (g *Gateway) CreateCheckout(ctx context.Context, req interfaces.CheckoutRequest) (*interfaces.CheckoutSession, error) {
	c := req.Customer
	body := intentionRequest{
		Amount:         req.AmountCents,
		Currency:       strings.ToUpper(req.Currency),
		PaymentMethods: g.cfg.IntegrationIDs,
		Items: []intentionItem{{
			Name:        truncate(req.Description, 50),
			Amount:      req.AmountCents,
			Description: truncate(req.Description, 255),
			Quantity:    1,
		}},
		BillingData: billingData{
			FirstName: orNA(c.FirstName), LastName: orNA(c.LastName),
			Email: orNA(c.Email), PhoneNumber: orNA(c.Phone),
			Apartment: "NA", Floor: "NA", Building: "NA",
			Street: orNA(c.Street), City: orNA(c.City), State: orNA(c.State),
			Country: "EG",
		},
		SpecialReference: req.MerchantRef,
		NotificationURL:  req.WebhookURL,
		RedirectionURL:   req.ReturnURL,
		Extras:           map[string]string{"payment_id": req.MerchantRef},
	}
	var res intentionResponse
	if err := g.post(ctx, "/v1/intention/", body, &res); err != nil {
		return nil, fmt.Errorf("paymob: creating the intention: %w", err)
	}
	if res.ClientSecret == "" {
		return nil, errors.New("paymob: the intention has no client secret")
	}

	orderID := res.IntentionOrderID
	if orderID == 0 && len(res.PaymentKeys) > 0 {
		orderID = res.PaymentKeys[0].OrderID
	}
	sess := &interfaces.CheckoutSession{
		RedirectURL: g.base + "/unifiedcheckout/?" + url.Values{
			"publicKey":    {g.cfg.PublicKey},
			"clientSecret": {res.ClientSecret},
		}.Encode(),
	}
	// The callbacks carry Paymob's order id, which the HMAC covers.
	if orderID != 0 {
		sess.SessionRef = strconv.FormatInt(orderID, 10)
	}
	return sess, nil
}

// callback is a transaction processed callback.
type callback struct {
	Type string          `json:"type"`
	Obj  json.RawMessage `json:"obj"`
}

type transaction struct {
	ID                   int64  `json:"id"`
	AmountCents          int64  `json:"amount_cents"`
	CreatedAt            string `json:"created_at"`
	Currency             string `json:"currency"`
	ErrorOccured         bool   `json:"error_occured"`
	HasParentTransaction bool   `json:"has_parent_transaction"`
	IntegrationID        int64  `json:"integration_id"`
	Is3DSecure           bool   `json:"is_3d_secure"`
	IsAuth               bool   `json:"is_auth"`
	IsCapture            bool   `json:"is_capture"`
	IsRefunded           bool   `json:"is_refunded"`
	IsStandalonePayment  bool   `json:"is_standalone_payment"`
	IsVoided             bool   `json:"is_voided"`
	Owner                int64  `json:"owner"`
	Pending              bool   `json:"pending"`
	Success              bool   `json:"success"`
	Order                struct {
		ID              int64  `json:"id"`
		MerchantOrderID string `json:"merchant_order_id"`
	} `json:"order"`
	SourceData struct {
		Pan     *string `json:"pan"`
		SubType *string `json:"sub_type"`
		Type    *string `json:"type"`
	} `json:"source_data"`
	PaymentKeyClaims struct {
		Extra map[string]any `json:"extra"`
	} `json:"payment_key_claims"`
	Data struct {
		Message string `json:"message"`
	} `json:"data"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// signedString is the callback fields Paymob's HMAC covers, in order.
func (t *transaction) signedString() string {
	b := strconv.FormatBool
	i := func(v int64) string { return strconv.FormatInt(v, 10) }
	return strings.Join([]string{
		i(t.AmountCents), t.CreatedAt, t.Currency, b(t.ErrorOccured),
		b(t.HasParentTransaction), i(t.ID), i(t.IntegrationID), b(t.Is3DSecure),
		b(t.IsAuth), b(t.IsCapture), b(t.IsRefunded), b(t.IsStandalonePayment),
		b(t.IsVoided), i(t.Order.ID), i(t.Owner), b(t.Pending),
		str(t.SourceData.Pan), str(t.SourceData.SubType), str(t.SourceData.Type),
		b(t.Success),
	}, "")
}

// Sign is the HMAC of a transaction callback's obj, as Paymob computes it.
func Sign(secret string, obj []byte) (string, error) {
	var t transaction
	if err := json.Unmarshal(obj, &t); err != nil {
		return "", err
	}
	return sign(secret, t.signedString()), nil
}

func sign(secret, s string) string {
	m := hmac.New(sha512.New, []byte(secret))
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

func (g *Gateway) VerifyWebhook(r *http.Request) (*interfaces.GatewayEvent, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		return nil, err
	}
	var cb callback
	if err := json.Unmarshal(raw, &cb); err != nil {
		return nil, interfaces.ErrInvalidSignature
	}
	if cb.Type != "TRANSACTION" {
		// Saved-card tokens and other notices: nothing to act on.
		return &interfaces.GatewayEvent{Status: interfaces.GatewayIgnored, Raw: raw}, nil
	}
	var t transaction
	if err := json.Unmarshal(cb.Obj, &t); err != nil {
		return nil, interfaces.ErrInvalidSignature
	}
	got := strings.ToLower(r.URL.Query().Get("hmac"))
	want := sign(g.cfg.HMACSecret, t.signedString())
	if got == "" || !hmac.Equal([]byte(got), []byte(want)) {
		return nil, interfaces.ErrInvalidSignature
	}

	ev := &interfaces.GatewayEvent{
		MerchantRef: t.Order.MerchantOrderID,
		ProviderRef: strconv.FormatInt(t.ID, 10),
		SessionRef:  strconv.FormatInt(t.Order.ID, 10),
		AmountCents: t.AmountCents,
		Currency:    t.Currency,
		Raw:         raw,
	}
	if ref, ok := t.PaymentKeyClaims.Extra["payment_id"].(string); ok && ref != "" {
		ev.MerchantRef = ref
	}
	switch {
	case t.IsRefunded || t.IsVoided || t.HasParentTransaction:
		// Refund and void notices; refunds are recorded when made.
		ev.Status = interfaces.GatewayIgnored
	case t.Pending:
		ev.Status = interfaces.GatewayPending
	case t.Success:
		ev.Status = interfaces.GatewaySucceeded
	default:
		ev.Status = interfaces.GatewayFailed
		ev.FailureReason = t.Data.Message
	}
	return ev, nil
}

type refundResponse struct {
	ID      int64 `json:"id"`
	Success bool  `json:"success"`
	Pending bool  `json:"pending"`
	Data    struct {
		Message string `json:"message"`
	} `json:"data"`
}

func (g *Gateway) Refund(ctx context.Context, req interfaces.RefundRequest) (*interfaces.RefundResult, error) {
	txID, err := strconv.ParseInt(req.ProviderRef, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("paymob: invalid transaction id %q", req.ProviderRef)
	}
	var res refundResponse
	if err := g.post(ctx, "/api/acceptance/void_refund/refund", map[string]any{
		"transaction_id": txID,
		"amount_cents":   req.AmountCents,
	}, &res); err != nil {
		return nil, fmt.Errorf("paymob: refunding: %w", err)
	}
	if !res.Success && !res.Pending {
		return nil, fmt.Errorf("paymob: refund declined: %s", res.Data.Message)
	}
	return &interfaces.RefundResult{ProviderRef: strconv.FormatInt(res.ID, 10)}, nil
}

func (g *Gateway) post(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Token "+g.cfg.SecretKey)
	res, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	rb, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return fmt.Errorf("status %d: %s", res.StatusCode, truncate(string(rb), 300))
	}
	return json.Unmarshal(rb, out)
}
