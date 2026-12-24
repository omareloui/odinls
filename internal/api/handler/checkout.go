package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/cart"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

// newAddressOption is the address picker's value for "a new address".
const newAddressOption = "new"

func (h *handler) GetCheckout(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())

	cli, err := h.ownClient(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	v, err := h.app.CartService.GetMyCartView(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	if redirect := checkoutCartRedirect(v); redirect != "" {
		return responder.Redirect(w, responder.WithPath(redirect))
	}

	in := checkoutInputFromValues(r.URL.Query())
	newGov := shipping.Governorate(strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("governorate"))))
	if r.URL.Query().Get("shipping_method") == "" {
		h.defaultCheckoutChoices(cli, in)
	}
	in.Token = newCheckoutToken()

	data, err := h.checkoutData(r.Context(), cli, v, in, newGov)
	if err != nil {
		return responder.Error(err)
	}
	h.fm.MapToForm(in, nil, data.Form)
	data.Form.SaveAddress = true
	setPayChoice(data, r.URL.Query())
	return responder.OK(responder.WithComponent(views.CheckoutPage(claims, data)))
}

func (h *handler) PlaceOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	claims := getClaims(ctx)

	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	in := checkoutInputFromValues(r.PostForm)
	in.Token = r.PostForm.Get("token")
	in.Note = r.PostForm.Get("note")
	if in.UsesNewAddress() {
		in.NewAddress = client.Address{
			Label:       r.PostForm.Get("label"),
			Governorate: shipping.Governorate(r.PostForm.Get("governorate")),
			City:        r.PostForm.Get("city"),
			Street:      r.PostForm.Get("street"),
			Building:    r.PostForm.Get("building"),
			Notes:       r.PostForm.Get("notes"),
			Phone:       r.PostForm.Get("phone"),
		}
	}
	saveAddress := isChecked(r.PostForm.Get("save_address"))

	// The client, the order and the saved address go in together; the
	// payment starts after the commit (it calls the gateway).
	var (
		cli *client.Client
		ord *order.Order
	)
	err := h.withinTx(ctx, func(ctx context.Context) error {
		var err error
		if cli, err = h.ownClient(ctx, claims); err != nil {
			return err
		}
		if ord, err = h.app.OrderService.PlaceStorefrontOrder(ctx, claims, in); err != nil {
			return err
		}
		if saveAddress && in.UsesNewAddress() && !hasAddress(cli, &in.NewAddress) {
			addr := in.NewAddress
			addr.IsDefault = len(cli.Addresses) == 0
			if _, err := h.app.ClientService.AddAddress(ctx, claims, cli.ID, &addr); err != nil {
				logger.FromCtx(ctx).Warn("saving the checkout address", zap.String("client", cli.ID), zap.Error(err))
			}
		}
		return nil
	})
	if err != nil {
		switch {
		case cli == nil:
			return responder.Error(err)
		case errors.Is(err, order.ErrCartEmpty):
			return responder.RedirectHX(w, responder.WithPath("/cart"))
		case errors.Is(err, order.ErrCartChanged):
			return responder.RedirectHX(w, responder.WithPath("/cart?changed=1"))
		}
		return h.checkoutFormError(r, claims, cli, in, saveAddress, err)
	}

	target := h.startCheckoutPayment(r, claims, ord)
	if strings.HasPrefix(target, "/") {
		return responder.RedirectHX(w, responder.WithPath(target))
	}
	return redirectExternal(w, r, target)
}

// checkoutFormError re-renders the checkout with err on its form.
func (h *handler) checkoutFormError(r *http.Request, claims *jwtadapter.AccessClaims, cli *client.Client, in *order.CheckoutInput, saveAddress bool, err error) (templ.Component, error) {
	v, verr := h.app.CartService.GetMyCartView(r.Context(), claims)
	if verr != nil {
		return responder.Error(verr)
	}

	data, derr := h.checkoutData(r.Context(), cli, v, in, in.NewAddress.Governorate)
	if derr != nil {
		return responder.Error(derr)
	}

	var valErr *formmap.ValidationError
	if errors.As(err, &valErr) {
		h.fm.MapToForm(in, valErr, data.Form)
	} else {
		h.fm.MapToForm(in, nil, data.Form)
	}
	data.Form.SaveAddress = saveAddress
	setPayChoice(data, r.PostForm)

	switch {
	case valErr != nil:
		data.Error = "Please check the highlighted fields."
	case errors.Is(err, order.ErrAddressRequired):
		data.Form.AddressID.Error = "Choose a delivery address"
	case errors.Is(err, shipping.ErrNotDeliverable):
		data.Error = "We don't deliver to that governorate yet. Choose another address, or pick up from the atelier."
	case errors.Is(err, shipping.ErrPickupUnavailable):
		data.Error = "Atelier pickup isn't available right now. Please choose delivery."
	case errors.Is(err, shipping.ErrInvalidMethod):
		data.Form.ShippingMethod.Error = "Choose how you'd like to get your order"
	case errors.Is(err, order.ErrInvalidCheckout):
		data.Error = "Something went wrong with this checkout. Please try again."
	default:
		return responder.Error(err)
	}
	// A failed attempt didn't use the token; keep it so a retry stays
	// idempotent.
	return responder.UnprocessableEntity(responder.WithComponent(views.CheckoutPage(claims, data)))
}

// checkoutData gathers what the checkout page shows besides the form
// values.
func (h *handler) checkoutData(ctx context.Context, cli *client.Client, v *cart.View, in *order.CheckoutInput, newGov shipping.Governorate) (*views.CheckoutData, error) {
	zones, err := h.app.ShippingService.GetDeliveryZones(ctx)
	if err != nil {
		return nil, err
	}

	data := &views.CheckoutData{
		Cart:            v,
		Addresses:       cli.Addresses,
		Zones:           zones,
		PickupAvailable: h.app.ShippingService.PickupAvailable(ctx),
		Form:            new(views.CheckoutFormData),
		Pay:             h.onlinePay(ctx),
	}

	sum := views.CheckoutSummary{Subtotal: v.Subtotal, Deposit: order.DepositForLines(v.Lines)}
	gov := newGov
	if in.ShippingMethod == shipping.Delivery && !in.UsesNewAddress() {
		if addr, ok := cli.AddressByID(in.AddressID); ok {
			gov = addr.Governorate
		}
	}
	if in.ShippingMethod.IsValid() && (in.ShippingMethod == shipping.Pickup || gov != "") {
		q, err := h.app.ShippingService.Quote(ctx, in.ShippingMethod, gov)
		switch {
		case err == nil:
			sum.Quote = q
		case errors.Is(err, shipping.ErrNotDeliverable):
			sum.ShippingNote = "We don't deliver to " + gov.View() + " yet."
		case errors.Is(err, shipping.ErrPickupUnavailable):
			sum.ShippingNote = "Atelier pickup isn't available."
		default:
			return nil, err
		}
	}
	data.Summary = sum
	return data, nil
}

// defaultCheckoutChoices preselects delivery to the default address when
// possible.
func (h *handler) defaultCheckoutChoices(cli *client.Client, in *order.CheckoutInput) {
	in.ShippingMethod = shipping.Delivery
	if addr, ok := cli.DefaultAddress(); ok {
		in.AddressID = addr.ID
	} else if len(cli.Addresses) > 0 {
		in.AddressID = cli.Addresses[0].ID
	}
}

// checkoutInputFromValues reads the shipping choices shared by the checkout
// page (query) and the place-order form.
func checkoutInputFromValues(v url.Values) *order.CheckoutInput {
	in := &order.CheckoutInput{
		ShippingMethod: shipping.Method(strings.ToUpper(strings.TrimSpace(v.Get("shipping_method")))),
		AddressID:      strings.TrimSpace(v.Get("address_id")),
	}
	if in.AddressID == newAddressOption {
		in.AddressID = ""
	}
	return in
}

// checkoutCartRedirect sends empty carts and carts with issues back to the
// cart page.
func checkoutCartRedirect(v *cart.View) string {
	switch {
	case v.IsEmpty():
		return "/cart"
	case v.HasIssues():
		return "/cart?changed=1"
	}
	return ""
}

func hasAddress(cli *client.Client, a *client.Address) bool {
	for _, b := range cli.Addresses {
		if b.Governorate == a.Governorate && strings.EqualFold(b.City, a.City) &&
			strings.EqualFold(b.Street, a.Street) && strings.EqualFold(b.Building, a.Building) && b.Phone == a.Phone {
			return true
		}
	}
	return false
}

// setPayChoice keeps the online payment choice, when it's still offered.
func setPayChoice(data *views.CheckoutData, v url.Values) {
	p, ok := payment.ParseProvider(v.Get("pay_with"))
	if ok && slices.Contains(data.Pay.Providers, p) {
		data.PayWith = string(p)
		data.PayFor = v.Get("pay_for")
	}
}

func newCheckoutToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func isChecked(v string) bool {
	return v == "on" || v == "true" || v == "1"
}
