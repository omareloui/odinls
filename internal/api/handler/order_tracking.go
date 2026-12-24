package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/web/views"
)

// orderActionMsg is the message for an order action's expected failures,
// "" for anything else.
func orderActionMsg(err error) string {
	var verr *formmap.ValidationError
	switch {
	case errors.Is(err, order.ErrDepositClosed):
		return "The deposit can't be changed at this stage."
	case errors.Is(err, errs.ErrInvalidFloat):
		return "Enter a valid amount."
	case errors.Is(err, order.ErrCannotCancel),
		errors.Is(err, order.ErrOrderClosed),
		errors.Is(err, order.ErrInvalidProgress),
		errors.Is(err, order.ErrNotCraftsman):
		return capitalize(err.Error()) + "."
	case errors.As(err, &verr):
		return "Check the refund amount and method."
	case errors.Is(err, payment.ErrRefundFailed):
		return "The online refund didn't go through. Try again, or check the provider's dashboard."
	}
	return ""
}

// CancelAccountOrder cancels the customer's own order.
func (h *handler) CancelAccountOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	ref := r.PathValue("ref")
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}

	ord, err := h.app.OrderService.CancelMyOrder(r.Context(), claims, ref, r.PostForm.Get("reason"))
	if errors.Is(err, order.ErrCannotCancel) {
		curr, gerr := h.app.OrderService.GetMyOrderByRef(r.Context(), claims, ref)
		if gerr != nil {
			return responder.Error(gerr)
		}
		return responder.UnprocessableEntity(responder.WithComponent(views.OrderCancelPanel(curr,
			"Work on this order has started, so it can't be canceled online. Contact us and we'll sort it out.")))
	}
	if err != nil {
		return responder.Error(err)
	}
	return responder.RedirectHX(w, responder.WithPath(views.AccountOrderPath(ord.Ref)))
}

func (h *handler) CancelOrderByStaff(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	ord, err := h.app.OrderService.CancelOrder(r.Context(), getClaims(r.Context()), r.PathValue("id"), r.PostForm.Get("reason"))
	return h.depositResponse(r, ord, err)
}

func (h *handler) RecordOrderRefund(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	f := r.PostForm
	amount, err := parseOptionalFloat(f.Get("amount"))
	if err != nil {
		return h.depositResponse(r, nil, err)
	}
	date, err := parseFormDate(f.Get("date"))
	if err != nil {
		return responder.BadRequest()
	}
	ord, err := h.app.OrderService.RecordRefund(r.Context(), getClaims(r.Context()), r.PathValue("id"), &order.Refund{
		Amount: amount,
		Method: order.RefundMethodEnum(f.Get("method")),
		Note:   f.Get("note"),
		Date:   date,
	})
	return h.depositResponse(r, ord, err)
}

func (h *handler) EditOrderMaterials(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	committed := r.PostForm.Get("committed") == "true"
	ord, err := h.app.OrderService.SetMaterialsCommitted(r.Context(), getClaims(r.Context()), r.PathValue("id"), committed)
	return h.depositResponse(r, ord, err)
}

// GetOrderItemsEditor is the order card's pieces editor.
func (h *handler) GetOrderItemsEditor(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	ord, err := h.app.OrderService.GetOrderByID(r.Context(), claims, r.PathValue("id"))
	if err != nil {
		return responder.Error(err)
	}
	return h.itemsEditor(r.Context(), claims, ord, "")
}

func (h *handler) EditOrderItemProgress(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	id, itemID := r.PathValue("id"), r.PathValue("itemID")
	progress := order.ItemProgressEnum(strings.TrimSpace(r.PostForm.Get("progress")))
	fromWork := r.PostForm.Get("view") == "work"

	ord, err := h.app.OrderService.UpdateItemProgress(r.Context(), claims, id, itemID, progress)
	msg := ""
	if err != nil {
		if msg = orderActionMsg(err); msg == "" {
			return responder.Error(err)
		}
		if ord, err = h.app.OrderService.GetOrderByID(r.Context(), claims, id); err != nil {
			return responder.Error(err)
		}
	}

	if fromWork {
		comp := views.WorkOrderCard(claims, ord, msg)
		if msg != "" {
			return responder.UnprocessableEntity(responder.WithComponent(comp))
		}
		return responder.OK(responder.WithComponent(comp))
	}
	return h.itemsEditor(r.Context(), claims, ord, msg)
}

func (h *handler) EditOrderItemCraftsman(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	id := r.PathValue("id")

	ord, err := h.app.OrderService.AssignItemCraftsman(r.Context(), claims, id, r.PathValue("itemID"), r.PostForm.Get("craftsman_id"))
	msg := ""
	if err != nil {
		if msg = orderActionMsg(err); msg == "" {
			return responder.Error(err)
		}
		if ord, err = h.app.OrderService.GetOrderByID(r.Context(), claims, id); err != nil {
			return responder.Error(err)
		}
	}
	return h.itemsEditor(r.Context(), claims, ord, msg)
}

// itemsEditor renders the pieces editor; admins get the craftsmen to
// assign.
func (h *handler) itemsEditor(ctx context.Context, claims *jwtadapter.AccessClaims, ord *order.Order, msg string) (templ.Component, error) {
	var craftsmen []user.User
	if claims.Role.IsAdmin() {
		users, err := h.app.UserService.GetUsers(ctx, actorFromClaims(claims))
		if err != nil {
			return responder.Error(err)
		}
		for _, u := range users {
			if u.IsCraftsman() {
				craftsmen = append(craftsmen, u)
			}
		}
	}
	comp := views.OrderItemsEditor(claims, ord, craftsmen, msg)
	if msg != "" {
		return responder.UnprocessableEntity(responder.WithComponent(comp))
	}
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) GetMyWork(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	ords, err := h.app.OrderService.GetMyWork(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.MyWorkPage(claims, ords)))
}
