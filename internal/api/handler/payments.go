package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

// maxPaymentPolls caps the return page's status checks (every 2s), after
// which it tells the customer we'll email them.
const maxPaymentPolls = 90

// onlinePay is what the customer can pay online with.
func (h *handler) onlinePay(ctx context.Context) views.OnlinePay {
	return views.OnlinePay{
		Providers: h.app.PaymentService.Providers(ctx),
		Sandbox:   h.app.PaymentService.Sandbox(ctx),
	}
}

// PayAccountOrder starts paying the customer's order online and sends them
// to the provider's payment page.
func (h *handler) PayAccountOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	ref := r.PathValue("ref")
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}

	provider, _ := payment.ParseProvider(r.PostForm.Get("provider"))
	purpose := order.PaymentPurposeEnum(r.PostForm.Get("purpose"))
	p, err := h.app.PaymentService.StartMyPayment(r.Context(), claims, ref, provider, purpose)
	if err == nil {
		return redirectExternal(w, r, p.RedirectURL)
	}

	msg := payErrorMsg(err)
	if msg == "" {
		logger.FromCtx(r.Context()).Error("starting an online payment", zap.String("order", ref), zap.Error(err))
		return responder.Error(err)
	}
	ord, gerr := h.app.OrderService.GetMyOrderByRef(r.Context(), claims, ref)
	if gerr != nil {
		return responder.Error(gerr)
	}
	return responder.UnprocessableEntity(responder.WithComponent(views.OrderPaymentPanel(ord, h.onlinePay(r.Context()), msg)))
}

// startCheckoutPayment starts the online payment chosen at checkout, for
// the order just placed. It returns where to send the customer.
func (h *handler) startCheckoutPayment(r *http.Request, claims *jwtadapter.AccessClaims, ord *order.Order) string {
	orderPage := views.AccountOrderPath(ord.Ref) + "?placed=1"
	provider, ok := payment.ParseProvider(r.PostForm.Get("pay_with"))
	if !ok || !provider.IsOnline() {
		return orderPage
	}
	purpose := order.PaymentPurposeEnum(r.PostForm.Get("pay_for"))
	if !ord.OnlinePayable(purpose) {
		purpose = order.PurposeFull
		if ord.OnlinePayable(order.PurposeDeposit) {
			purpose = order.PurposeDeposit
		}
	}
	p, err := h.app.PaymentService.StartMyPayment(r.Context(), claims, ord.Ref, provider, purpose)
	if err != nil {
		logger.FromCtx(r.Context()).Warn("starting the checkout's online payment", zap.String("order", ord.ID), zap.Error(err))
		return orderPage + "&payment=failed"
	}
	return p.RedirectURL
}

// GetAccountPayment is where the provider sends the customer back: it
// waits for the provider's webhook. Query parameters from the provider are
// never trusted.
func (h *handler) GetAccountPayment(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	ref := r.PathValue("ref")
	p, err := h.app.PaymentService.GetMyPayment(r.Context(), claims, ref, r.PathValue("paymentID"))
	if err != nil {
		return responder.Error(err)
	}
	ord, err := h.app.OrderService.GetMyOrderByRef(r.Context(), claims, ref)
	if err != nil {
		return responder.Error(err)
	}
	poll, _ := strconv.Atoi(r.URL.Query().Get("poll"))
	return responder.OK(responder.WithComponent(views.PaymentReturnPage(claims, ord, p, poll, maxPaymentPolls)))
}

// PaymentWebhook takes a provider's payment webhook.
func (h *handler) PaymentWebhook(w http.ResponseWriter, r *http.Request) {
	provider, ok := payment.ParseProvider(r.PathValue("provider"))
	if !ok || !provider.IsOnline() {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	err := h.app.PaymentService.HandleWebhook(r.Context(), provider, r)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, interfaces.ErrInvalidSignature):
		logger.FromCtx(r.Context()).Warn("rejected a payment webhook", zap.String("provider", string(provider)))
		http.Error(w, "invalid signature", http.StatusBadRequest)
	case errors.Is(err, errs.ErrDocumentNotFound):
		http.NotFound(w, r)
	default:
		// The provider retries; the retry completes what failed.
		logger.FromCtx(r.Context()).Error("handling a payment webhook", zap.String("provider", string(provider)), zap.Error(err))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
	}
}

// RefundOrderOnline sends a canceled order's online payments back.
func (h *handler) RefundOrderOnline(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	_, err := h.app.PaymentService.RefundOrder(r.Context(), getClaims(r.Context()), r.PathValue("id"))
	if err == nil {
		ord, gerr := h.app.OrderService.GetOrderByID(r.Context(), getClaims(r.Context()), r.PathValue("id"), orderPopulateOpts...)
		if gerr != nil {
			return responder.Error(gerr)
		}
		return responder.OK(responder.WithComponent(views.Order(ord)))
	}
	return h.depositResponse(r, nil, err)
}

func payErrorMsg(err error) string {
	switch {
	case errors.Is(err, payment.ErrUnavailable):
		return "Online payment isn't available right now. Please try another way."
	case errors.Is(err, payment.ErrNotPayable):
		return "This order can't be paid online at this stage."
	case errors.Is(err, payment.ErrGateway):
		return "We couldn't reach the payment provider. Please try again in a moment."
	}
	return ""
}

// redirectExternal sends the browser to another site (a payment page). HTMX
// requests get HX-Redirect, as HX-Location only works within the site.
func redirectExternal(w http.ResponseWriter, r *http.Request, target string) (templ.Component, error) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		return responder.OK()
	}
	w.Header().Set("Location", target)
	return nil, errs.NewRespError(http.StatusSeeOther, "")
}
