// Package fawry is the FawryPay payment gateway: the hosted Express
// Checkout, signed V2 server notifications and refunds.
package fawry

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/interfaces"
)

const (
	SandboxBaseURL = "https://atfawry.fawrystaging.com"
	LiveBaseURL    = "https://atfawry.com"
	maxBody        = 1 << 20
)

type Config struct {
	MerchantCode string
	// SecureKey signs requests and notifications.
	SecureKey string
	// Sandbox uses Fawry's staging environment.
	Sandbox bool
	// BaseURL overrides the environment's URL.
	BaseURL string
	Client  *http.Client
}

func (c Config) Enabled() bool {
	return c.MerchantCode != "" && c.SecureKey != ""
}

type Gateway struct {
	cfg    Config
	base   string
	client *http.Client
}

func New(cfg Config) *Gateway {
	g := &Gateway{cfg: cfg, base: strings.TrimRight(cfg.BaseURL, "/"), client: cfg.Client}
	if g.base == "" {
		g.base = LiveBaseURL
		if cfg.Sandbox {
			g.base = SandboxBaseURL
		}
	}
	if g.client == nil {
		g.client = &http.Client{Timeout: 30 * time.Second}
	}
	return g
}

var _ interfaces.PaymentGateway = (*Gateway)(nil)

// money is an amount as Fawry signs it: two decimals.
func money(cents int64) string {
	return fmt.Sprintf("%.2f", float64(cents)/100)
}

func sha(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(sum[:])
}

type chargeItem struct {
	ItemID      string      `json:"itemId"`
	Description string      `json:"description"`
	Price       json.Number `json:"price"`
	Quantity    int         `json:"quantity"`
}

type chargeRequest struct {
	MerchantCode   string       `json:"merchantCode"`
	MerchantRefNum string       `json:"merchantRefNum"`
	CustomerMobile string       `json:"customerMobile,omitempty"`
	CustomerEmail  string       `json:"customerEmail,omitempty"`
	CustomerName   string       `json:"customerName,omitempty"`
	Language       string       `json:"language"`
	ChargeItems    []chargeItem `json:"chargeItems"`
	ReturnURL      string       `json:"returnUrl"`
	OrderWebHook   string       `json:"orderWebHookUrl,omitempty"`
	Signature      string       `json:"signature"`
}

func (g *Gateway) CreateCheckout(ctx context.Context, req interfaces.CheckoutRequest) (*interfaces.CheckoutSession, error) {
	price := money(req.AmountCents)
	item := chargeItem{ItemID: req.MerchantRef, Description: req.Description, Price: json.Number(price), Quantity: 1}
	c := req.Customer
	body := chargeRequest{
		MerchantCode:   g.cfg.MerchantCode,
		MerchantRefNum: req.MerchantRef,
		CustomerMobile: c.Phone,
		CustomerEmail:  c.Email,
		CustomerName:   strings.TrimSpace(c.FirstName + " " + c.LastName),
		Language:       "en-gb",
		ChargeItems:    []chargeItem{item},
		ReturnURL:      req.ReturnURL,
		OrderWebHook:   req.WebhookURL,
		// merchantCode + merchantRefNum + customerProfileId (none) +
		// returnUrl + each item's itemId, quantity and price + secureKey.
		Signature: sha(g.cfg.MerchantCode, req.MerchantRef, "", req.ReturnURL,
			item.ItemID, strconv.Itoa(item.Quantity), price, g.cfg.SecureKey),
	}

	rb, status, err := g.post(ctx, "/fawrypay-api/api/payments/init", body)
	if err != nil {
		return nil, fmt.Errorf("fawry: starting the checkout: %w", err)
	}
	// The response is the checkout page URL, as plain text.
	link := strings.Trim(strings.TrimSpace(string(rb)), `"`)
	if status != http.StatusOK || !strings.HasPrefix(link, "https://") {
		return nil, fmt.Errorf("fawry: starting the checkout: status %d: %.300s", status, rb)
	}
	return &interfaces.CheckoutSession{RedirectURL: link}, nil
}

// notification is the V2 server notification.
type notification struct {
	RequestID              string      `json:"requestId"`
	FawryRefNumber         string      `json:"fawryRefNumber"`
	MerchantRefNumber      string      `json:"merchantRefNumber"`
	PaymentAmount          json.Number `json:"paymentAmount"`
	OrderAmount            json.Number `json:"orderAmount"`
	OrderStatus            string      `json:"orderStatus"`
	PaymentMethod          string      `json:"paymentMethod"`
	PaymentReferenceNumber string      `json:"paymentRefrenceNumber"`
	FailureReason          string      `json:"failureReason"`
	MessageSignature       string      `json:"messageSignature"`
}

// cents reads a decimal amount.
func cents(n json.Number) (int64, error) {
	f, err := n.Float64()
	if err != nil {
		return 0, err
	}
	return int64(math.Round(f * 100)), nil
}

// signature is the notification's expected messageSignature.
func (n *notification) signature(secureKey string) (string, error) {
	paid, err := cents(n.PaymentAmount)
	if err != nil {
		return "", err
	}
	ordered, err := cents(n.OrderAmount)
	if err != nil {
		return "", err
	}
	return sha(n.FawryRefNumber, n.MerchantRefNumber, money(paid), money(ordered),
		n.OrderStatus, n.PaymentMethod, n.PaymentReferenceNumber, secureKey), nil
}

// SignNotification fills a V2 notification's messageSignature (for tests
// and tools).
func SignNotification(secureKey string, body []byte) ([]byte, error) {
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	var n notification
	if err := json.Unmarshal(body, &n); err != nil {
		return nil, err
	}
	sig, err := n.signature(secureKey)
	if err != nil {
		return nil, err
	}
	m["messageSignature"] = sig
	return json.Marshal(m)
}

func (g *Gateway) VerifyWebhook(r *http.Request) (*interfaces.GatewayEvent, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		return nil, err
	}
	var n notification
	if err := json.Unmarshal(raw, &n); err != nil {
		return nil, interfaces.ErrInvalidSignature
	}
	want, err := n.signature(g.cfg.SecureKey)
	if err != nil || n.MessageSignature == "" ||
		!hmac.Equal([]byte(strings.ToLower(n.MessageSignature)), []byte(want)) {
		return nil, interfaces.ErrInvalidSignature
	}

	amount, _ := cents(n.OrderAmount)
	ev := &interfaces.GatewayEvent{
		MerchantRef: n.MerchantRefNumber,
		ProviderRef: n.FawryRefNumber,
		AmountCents: amount,
		Currency:    "EGP",
		Raw:         raw,
	}
	switch strings.ToUpper(n.OrderStatus) {
	case "PAID":
		ev.Status = interfaces.GatewaySucceeded
	case "NEW", "UNPAID":
		// e.g. waiting to be paid at a Fawry outlet.
		ev.Status = interfaces.GatewayPending
	case "EXPIRED", "CANCELED", "CANCELLED", "FAILED":
		ev.Status = interfaces.GatewayFailed
		ev.FailureReason = n.FailureReason
		if ev.FailureReason == "" {
			ev.FailureReason = "The payment " + strings.ToLower(n.OrderStatus) + "."
		}
	default:
		// Refund notices and the like.
		ev.Status = interfaces.GatewayIgnored
	}
	return ev, nil
}

type refundResponse struct {
	StatusCode        int    `json:"statusCode"`
	StatusDescription string `json:"statusDescription"`
}

func (g *Gateway) Refund(ctx context.Context, req interfaces.RefundRequest) (*interfaces.RefundResult, error) {
	if req.ProviderRef == "" {
		return nil, errors.New("fawry: refund without a reference number")
	}
	amount := money(req.AmountCents)
	reason := req.Reason
	body := map[string]any{
		"merchantCode":    g.cfg.MerchantCode,
		"referenceNumber": req.ProviderRef,
		"refundAmount":    json.Number(amount),
		"reason":          reason,
		"signature":       sha(g.cfg.MerchantCode, req.ProviderRef, amount, reason, g.cfg.SecureKey),
	}
	rb, status, err := g.post(ctx, "/ECommerceWeb/Fawry/payments/refund", body)
	if err != nil {
		return nil, fmt.Errorf("fawry: refunding: %w", err)
	}
	var res refundResponse
	if err := json.Unmarshal(rb, &res); err != nil || status != http.StatusOK || res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fawry: refund declined: status %d: %.300s", status, rb)
	}
	// Fawry has no refund id; the caller's key stands in for it.
	return &interfaces.RefundResult{ProviderRef: req.IdempotencyKey}, nil
}

func (g *Gateway) post(ctx context.Context, path string, body any) ([]byte, int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.base+path, bytes.NewReader(b))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := g.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	rb, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	return rb, res.StatusCode, err
}
