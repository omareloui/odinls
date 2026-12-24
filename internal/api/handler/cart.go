package handler

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/cart"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

// The cart acts on the signed-in user's own cart only.

func (h *handler) GetCart(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	v, err := h.app.CartService.GetMyCartView(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.CartPage(claims, v, cartNotice(r))))
}

// GetCartCount is the header's cart link, loaded lazily on every page.
func (h *handler) GetCartCount(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	if claims == nil {
		return responder.OK(responder.WithComponent(templ.NopComponent))
	}
	c, err := h.app.CartService.GetMyCart(r.Context(), claims)
	if err != nil {
		logger.FromCtx(r.Context()).Error("counting the cart", zap.Error(err))
		return responder.OK(responder.WithComponent(views.CartLink(0, false)))
	}
	return responder.OK(responder.WithComponent(views.CartLink(c.Count(), false)))
}

func (h *handler) AddCartItem(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)

	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	variantID := strings.TrimSpace(r.PostForm.Get("variant_id"))
	qty, err := parseQty(r.PostForm.Get("quantity"), 1)
	if err != nil || variantID == "" {
		return responder.UnprocessableEntity(responder.WithComponent(views.AddToCartStatus(false, "Pick a valid quantity.")))
	}

	c, err := h.app.CartService.AddItem(ctx, claims, variantID, qty, personalizationFromForm(r.PostForm))
	if err != nil {
		if msg := cartErrMessage(err); msg != "" {
			return responder.UnprocessableEntity(responder.WithComponent(views.AddToCartStatus(false, msg)))
		}
		return responder.Error(err)
	}

	return responder.OK(
		responder.WithOOBComponent(w, ctx, views.CartLink(c.Count(), true)),
		responder.WithComponent(views.AddToCartStatus(true, "Added to your cart.")))
}

func (h *handler) UpdateCartItem(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	qty, err := parseQty(r.PostForm.Get("quantity"), 0)
	if err != nil {
		return h.cartBody(w, r, "Pick a quantity between 0 and "+strconv.Itoa(cart.MaxQty)+".")
	}

	if _, err := h.app.CartService.UpdateQty(r.Context(), claims, r.PathValue("key"), qty); err != nil {
		if msg := cartErrMessage(err); msg != "" {
			return h.cartBody(w, r, msg)
		}
		return responder.Error(err)
	}
	return h.cartBody(w, r, "")
}

func (h *handler) RemoveCartItem(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	if _, err := h.app.CartService.RemoveItem(r.Context(), claims, r.PathValue("key")); err != nil {
		return responder.Error(err)
	}
	return h.cartBody(w, r, "")
}

// cartBody answers a cart change with the refreshed cart and header count.
func (h *handler) cartBody(w http.ResponseWriter, r *http.Request, msg string) (templ.Component, error) {
	ctx := r.Context()
	v, err := h.app.CartService.GetMyCartView(ctx, getClaims(ctx))
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(
		responder.WithOOBComponent(w, ctx, views.CartLink(v.Count, true)),
		responder.WithComponent(views.CartBody(v, msg)))
}

// parseQty parses a quantity field; empty means def.
func parseQty(val string, def int) (int, error) {
	if strings.TrimSpace(val) == "" {
		return def, nil
	}
	return parseQtyLimit(val, cart.MaxQty)
}

// parseQtyLimit parses a whole number between 0 and limit.
func parseQtyLimit(val string, limit int) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(val))
	if err != nil || n < 0 || n > limit {
		return 0, errs.ErrInvalidNumber
	}
	return n, nil
}

// personalizationFromForm collects the personalization fields of an
// add-to-cart form (views.PersonalizationInputPrefix + field key).
func personalizationFromForm(f url.Values) map[string]string {
	var out map[string]string
	for k, vals := range f {
		key, ok := strings.CutPrefix(k, views.PersonalizationInputPrefix)
		if !ok || key == "" || len(vals) == 0 {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[key] = vals[0]
	}
	return out
}

// cartErrMessage is the customer-facing message for cart errors, or "" for
// unexpected ones.
func cartErrMessage(err error) string {
	var perr *product.PersonalizationError
	switch {
	case errors.As(err, &perr):
		return "Check your personalization: " + perr.Error() + "."
	case errors.Is(err, cart.ErrTooLong):
		return "That personalization is too long."
	case errors.Is(err, cart.ErrInvalidQty):
		return "Pick a quantity between 1 and " + strconv.Itoa(cart.MaxQty) + "."
	case errors.Is(err, cart.ErrCartFull):
		return "Your cart is full. Check out or remove something first."
	case errors.Is(err, cart.ErrSoldOut):
		return "Sorry, this piece just sold out."
	case errors.Is(err, cart.ErrNotEnoughQty):
		return "There aren't that many left in stock."
	case errors.Is(err, cart.ErrUnavailable), errors.Is(err, errs.ErrInvalidID):
		return "This piece can't be ordered right now."
	case errors.Is(err, errs.ErrDocumentNotFound):
		return "That item isn't in your cart anymore."
	}
	return ""
}

// cartNotice is a message passed to the cart page in the URL (e.g. after a
// checkout found the cart changed).
func cartNotice(r *http.Request) string {
	if r.URL.Query().Get("changed") != "" {
		return "Some pieces in your cart changed since you added them. Please review your cart."
	}
	return ""
}
