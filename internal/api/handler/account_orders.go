package handler

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

func (h *handler) GetAccountOrders(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	ords, err := h.app.OrderService.GetMyOrders(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.AccountOrdersPage(claims, ords)))
}

func (h *handler) GetAccountOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	ord, err := h.app.OrderService.GetMyOrderByRef(r.Context(), claims, r.PathValue("ref"))
	if err != nil {
		return responder.Error(err)
	}
	q := r.URL.Query()
	return responder.OK(responder.WithComponent(views.AccountOrderPage(claims, ord, views.AccountOrderView{
		JustPlaced:    q.Get("placed") != "",
		PaymentNotice: q.Get("payment"),
		Pay:           h.onlinePay(r.Context()),
	})))
}

func (h *handler) AddAccountOrderProof(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)
	ref := r.PathValue("ref")

	ord, err := h.app.OrderService.GetMyOrderByRef(ctx, claims, ref)
	if err != nil {
		return responder.Error(err)
	}
	proofErr := func(msg string) (templ.Component, error) {
		return responder.UnprocessableEntity(responder.WithComponent(views.OrderPaymentPanel(ord, h.onlinePay(ctx), msg)))
	}

	max := h.cfg.UploadMaxBytes
	r.Body = http.MaxBytesReader(w, r.Body, max+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return proofErr(fmt.Sprintf("That file is too large (max %d MB).", max>>20))
		}
		return responder.BadRequest()
	}
	defer r.MultipartForm.RemoveAll()

	files := r.MultipartForm.File["proof"]
	if len(files) != 1 {
		return proofErr("Choose one file to upload.")
	}
	if files[0].Size > max {
		return proofErr(fmt.Sprintf("That file is too large (max %d MB).", max>>20))
	}
	f, err := files[0].Open()
	if err != nil {
		return responder.Error(err)
	}
	defer f.Close()

	updated, err := h.app.OrderService.AddPaymentProof(ctx, claims, ref, f, firstOrEmpty(r.MultipartForm.Value["note"]))
	if err != nil {
		switch {
		case errors.Is(err, order.ErrInvalidProof), errors.Is(err, order.ErrTooManyProofs), errors.Is(err, order.ErrDepositClosed):
			return proofErr(capitalize(err.Error()) + ".")
		}
		logger.FromCtx(ctx).Error("adding a payment proof", zap.String("order", ord.ID), zap.Error(err))
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.OrderPaymentPanel(updated, h.onlinePay(ctx), "")))
}

// GetAccountOrderProof serves a payment proof of the customer's own order.
func (h *handler) GetAccountOrderProof(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r.Context())
	f, p, err := h.app.OrderService.OpenMyPaymentProof(r.Context(), claims, r.PathValue("ref"), r.PathValue("proofID"))
	serveProof(w, r, f, p, err)
}

// GetOrderProof serves any order's payment proof to staff.
func (h *handler) GetOrderProof(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r.Context())
	f, p, err := h.app.OrderService.OpenPaymentProof(r.Context(), claims, r.PathValue("id"), r.PathValue("proofID"))
	serveProof(w, r, f, p, err)
}

func serveProof(w http.ResponseWriter, r *http.Request, f io.ReadCloser, p *order.Proof, err error) {
	if err != nil {
		switch {
		case errors.Is(err, errs.ErrForbidden):
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		case errors.Is(err, errs.ErrDocumentNotFound), errors.Is(err, errs.ErrInvalidID):
			http.NotFound(w, r)
		default:
			logger.FromCtx(r.Context()).Error("opening a payment proof", zap.Error(err))
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
		return
	}
	defer f.Close()

	h := w.Header()
	h.Set("Content-Type", p.ContentType)
	h.Set("Content-Disposition", "inline")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	// Proofs are user uploads: never let one run scripts (e.g. a crafted
	// PDF) in the site's origin.
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; style-src 'unsafe-inline'")
	if _, err := io.Copy(w, f); err != nil {
		logger.FromCtx(r.Context()).Warn("serving a payment proof", zap.Error(err))
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
