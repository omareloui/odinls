// Package stripe is the Stripe payment gateway: hosted Checkout Sessions,
// signed webhooks and refunds, over Stripe's HTTP API.
package stripe

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/interfaces"
)

const (
	DefaultBaseURL = "https://api.stripe.com"
	// DefaultTolerance is how old a webhook's timestamp may be.
	DefaultTolerance = 5 * time.Minute
	maxBody          = 1 << 20
)

type Config struct {
	// SecretKey is the API key (sk_test_... / sk_live_...).
	SecretKey string
	// WebhookSecret signs the webhooks of the endpoint (whsec_...). Send
	// the checkout.session.completed, .async_payment_succeeded,
	// .async_payment_failed and .expired events to it.
	WebhookSecret string
	BaseURL       string
	Tolerance     time.Duration
	Client        *http.Client
	Now           func() time.Time
}

func (c Config) Enabled() bool {
	return c.SecretKey != "" && c.WebhookSecret != ""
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
	if g.cfg.Tolerance <= 0 {
		g.cfg.Tolerance = DefaultTolerance
	}
	if g.cfg.Now == nil {
		g.cfg.Now = time.Now
	}
	return g
}

var _ interfaces.PaymentGateway = (*Gateway)(nil)

type session struct {
	ID                string            `json:"id"`
	URL               string            `json:"url"`
	ClientReferenceID string            `json:"client_reference_id"`
	PaymentIntent     string            `json:"payment_intent"`
	PaymentStatus     string            `json:"payment_status"`
	AmountTotal       int64             `json:"amount_total"`
	Currency          string            `json:"currency"`
	Metadata          map[string]string `json:"metadata"`
}

func (g *Gateway) CreateCheckout(ctx context.Context, req interfaces.CheckoutRequest) (*interfaces.CheckoutSession, error) {
	cancelURL := req.CancelURL
	if cancelURL == "" {
		cancelURL = req.ReturnURL
	}
	form := url.Values{
		"mode":                                   {"payment"},
		"success_url":                            {req.ReturnURL},
		"cancel_url":                             {cancelURL},
		"client_reference_id":                    {req.MerchantRef},
		"line_items[0][quantity]":                {"1"},
		"line_items[0][price_data][currency]":    {strings.ToLower(req.Currency)},
		"line_items[0][price_data][unit_amount]": {strconv.FormatInt(req.AmountCents, 10)},
		"line_items[0][price_data][product_data][name]": {req.Description},
		"metadata[payment_id]":                          {req.MerchantRef},
		"payment_intent_data[metadata][payment_id]":     {req.MerchantRef},
	}
	if req.Customer.Email != "" {
		form.Set("customer_email", req.Customer.Email)
	}
	var s session
	// One session per payment, even if the call is retried.
	if err := g.post(ctx, "/v1/checkout/sessions", form, "checkout-"+req.MerchantRef, &s); err != nil {
		return nil, fmt.Errorf("stripe: creating the checkout session: %w", err)
	}
	if s.URL == "" {
		return nil, fmt.Errorf("stripe: checkout session %s has no URL", s.ID)
	}
	return &interfaces.CheckoutSession{RedirectURL: s.URL, SessionRef: s.ID}, nil
}

type event struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object json.RawMessage `json:"object"`
	} `json:"data"`
}

// Sign is the Stripe-Signature header for payload at t.
func Sign(secret string, t time.Time, payload []byte) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	return "t=" + ts + ",v1=" + signature(secret, ts, payload)
}

func signature(secret, ts string, payload []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts))
	m.Write([]byte("."))
	m.Write(payload)
	return hex.EncodeToString(m.Sum(nil))
}

// verify checks a Stripe-Signature header against payload.
func (g *Gateway) verify(header string, payload []byte) bool {
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return false
	}
	if age := g.cfg.Now().Sub(time.Unix(sec, 0)); age > g.cfg.Tolerance || age < -g.cfg.Tolerance {
		return false
	}
	want := []byte(signature(g.cfg.WebhookSecret, ts, payload))
	for _, s := range sigs {
		if hmac.Equal([]byte(s), want) {
			return true
		}
	}
	return false
}

func (g *Gateway) VerifyWebhook(r *http.Request) (*interfaces.GatewayEvent, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		return nil, err
	}
	if !g.verify(r.Header.Get("Stripe-Signature"), raw) {
		return nil, interfaces.ErrInvalidSignature
	}
	var ev event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return nil, fmt.Errorf("stripe: reading the event: %w", err)
	}

	out := &interfaces.GatewayEvent{Status: interfaces.GatewayIgnored, Raw: raw}
	if !strings.HasPrefix(ev.Type, "checkout.session.") {
		return out, nil
	}
	var s session
	if err := json.Unmarshal(ev.Data.Object, &s); err != nil {
		return nil, fmt.Errorf("stripe: reading the session: %w", err)
	}
	out.MerchantRef = s.ClientReferenceID
	if out.MerchantRef == "" {
		out.MerchantRef = s.Metadata["payment_id"]
	}
	out.ProviderRef = s.PaymentIntent
	out.SessionRef = s.ID
	out.AmountCents = s.AmountTotal
	out.Currency = strings.ToUpper(s.Currency)

	switch ev.Type {
	case "checkout.session.completed":
		if s.PaymentStatus == "paid" {
			out.Status = interfaces.GatewaySucceeded
		} else {
			// Delayed methods settle with async_payment_succeeded.
			out.Status = interfaces.GatewayPending
		}
	case "checkout.session.async_payment_succeeded":
		out.Status = interfaces.GatewaySucceeded
	case "checkout.session.async_payment_failed":
		out.Status = interfaces.GatewayFailed
		out.FailureReason = "The payment didn't go through."
	case "checkout.session.expired":
		out.Status = interfaces.GatewayFailed
		out.FailureReason = "The checkout expired before it was paid."
	}
	return out, nil
}

type refund struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func (g *Gateway) Refund(ctx context.Context, req interfaces.RefundRequest) (*interfaces.RefundResult, error) {
	form := url.Values{
		"payment_intent": {req.ProviderRef},
		"amount":         {strconv.FormatInt(req.AmountCents, 10)},
	}
	if req.Reason != "" {
		form.Set("metadata[reason]", req.Reason)
	}
	var rf refund
	if err := g.post(ctx, "/v1/refunds", form, req.IdempotencyKey, &rf); err != nil {
		return nil, fmt.Errorf("stripe: refunding: %w", err)
	}
	if rf.Status == "failed" || rf.Status == "canceled" {
		return nil, fmt.Errorf("stripe: refund %s %s", rf.ID, rf.Status)
	}
	return &interfaces.RefundResult{ProviderRef: rf.ID}, nil
}

func (g *Gateway) post(ctx context.Context, path string, form url.Values, idempotencyKey string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+g.cfg.SecretKey)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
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
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(rb, &e)
		return fmt.Errorf("status %d: %s", res.StatusCode, e.Error.Message)
	}
	return json.Unmarshal(rb, out)
}
