package handler

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/web/views"
)

var orderPopulateOpts = []order.RetrieveOptsFunc{order.WithPopulatedClient}

func (h *handler) GetOrders(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())

	filter := views.OrdersFilter{
		Source:        order.SourceEnum(r.URL.Query().Get("source")),
		DepositStatus: order.DepositStatusEnum(r.URL.Query().Get("deposit")),
	}
	opts := slices.Clone(orderPopulateOpts)
	if slices.Contains(order.SourcesEnums(), filter.Source) {
		opts = append(opts, order.WithSource(filter.Source))
	} else {
		filter.Source = ""
	}
	if slices.Contains(order.DepositStatusesEnums(), filter.DepositStatus) {
		opts = append(opts, order.WithDepositStatus(filter.DepositStatus))
	} else {
		filter.DepositStatus = ""
	}

	ords, err := h.app.OrderService.GetOrders(r.Context(), claims, opts...)
	if err != nil {
		return responder.Error(err)
	}

	prods, clients, err := h.getProdsAndClients(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}
	return responder.OK(responder.WithComponent(views.OrdersPage(claims, prods, clients, ords, filter)))
}

func (h *handler) ConfirmOrderDeposit(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ord, err := h.app.OrderService.ConfirmDeposit(r.Context(), getClaims(r.Context()), r.PathValue("id"))
	return h.depositResponse(r, ord, err)
}

func (h *handler) RejectOrderDeposit(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	ord, err := h.app.OrderService.RejectDepositProof(r.Context(), getClaims(r.Context()), r.PathValue("id"), r.PostForm.Get("note"))
	return h.depositResponse(r, ord, err)
}

func (h *handler) EditOrderDeposit(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if err := r.ParseForm(); err != nil {
		return responder.BadRequest()
	}
	pct, err := parseOptionalFloat(r.PostForm.Get("percent"))
	if err != nil {
		return h.depositResponse(r, nil, err)
	}
	ord, err := h.app.OrderService.SetDepositPercent(r.Context(), getClaims(r.Context()), r.PathValue("id"), pct)
	return h.depositResponse(r, ord, err)
}

// depositResponse answers an order card action (deposit, cancel, refund,
// materials) with the refreshed card, or the card with the action's error.
func (h *handler) depositResponse(r *http.Request, ord *order.Order, err error) (templ.Component, error) {
	if err == nil {
		return responder.OK(responder.WithComponent(views.Order(ord)))
	}

	msg := orderActionMsg(err)
	if errors.Is(err, errs.ErrInvalidFloat) && r.URL.Path == views.DashPath("orders", r.PathValue("id"), "deposit") {
		msg = "Enter a percent between 0 and 100."
	}
	if msg == "" {
		return responder.Error(err)
	}
	curr, gerr := h.app.OrderService.GetOrderByID(r.Context(), getClaims(r.Context()), r.PathValue("id"), orderPopulateOpts...)
	if gerr != nil {
		return responder.Error(gerr)
	}
	return responder.UnprocessableEntity(responder.WithComponent(views.OrderWithError(curr, msg)))
}

func (h *handler) CreateOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())

	input, err := parseOrderForm(r)
	if err != nil {
		return responder.BadRequest()
	}

	prods, clients, err := h.getProdsAndClients(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	submitted := *input
	created, err := h.app.OrderService.CreateOrder(r.Context(), claims, input, orderPopulateOpts...)
	if err != nil {
		fd := new(views.OrderFormData)
		_ = h.fm.MapToForm(&submitted, err, fd)
		comp := views.CreateOrderForm(&submitted, prods, clients, fd)
		return responder.Error(err, responder.WithComponentIfValidationErr(comp))
	}

	return responder.OK(responder.WithOOBComponent(w, r.Context(), views.OrderOOB(created)),
		responder.WithComponent(views.CreateOrderForm(new(order.Order), prods, clients,
			views.NewDefaultOrderFormData())))
}

func (h *handler) GetOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	ord, err := h.app.OrderService.GetOrderByID(r.Context(), claims, id, orderPopulateOpts...)
	if err != nil {
		return responder.Error(err)
	}

	return responder.OK(responder.WithComponent(views.Order(ord)))
}

func (h *handler) GetEditOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	ord, err := h.app.OrderService.GetOrderByID(r.Context(), claims, id)
	if err != nil {
		return responder.Error(err)
	}

	prods, clients, err := h.getProdsAndClients(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	// Amounts paid online aren't editable; saving keeps them.
	formOrd := *ord
	formOrd.ReceivedAmounts = nil
	for _, ra := range ord.ReceivedAmounts {
		if !ra.Online() {
			formOrd.ReceivedAmounts = append(formOrd.ReceivedAmounts, ra)
		}
	}
	fd := new(views.OrderFormData)
	_ = h.fm.MapToForm(&formOrd, nil, fd)

	return responder.OK(responder.WithComponent(views.EditOrder(ord, prods, clients, fd)))
}

func (h *handler) EditOrder(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	claims := getClaims(r.Context())

	input, err := parseOrderForm(r)
	if err != nil {
		return responder.BadRequest()
	}

	submitted := *input
	submitted.ID = id
	updated, err := h.app.OrderService.UpdateOrderByID(r.Context(), claims, id, input, orderPopulateOpts...)
	if err != nil {
		prods, clients, perr := h.getProdsAndClients(r.Context(), claims)
		if perr != nil {
			return responder.Error(perr)
		}
		fd := new(views.OrderFormData)
		_ = h.fm.MapToForm(&submitted, err, fd)
		comp := views.EditOrder(&submitted, prods, clients, fd)
		return responder.Error(err, responder.WithComponentIfValidationErr(comp))
	}

	return responder.OK(responder.WithComponent(views.Order(updated)))
}

func (h *handler) getProdsAndClients(ctx context.Context, claims *jwtadapter.AccessClaims) ([]product.Product, []client.Client, error) {
	prods, err := h.app.ProductService.GetProducts(ctx, claims)
	if err != nil {
		return nil, nil, err
	}
	clients, err := h.app.ClientService.GetClients(ctx, claims)
	if err != nil {
		return nil, nil, err
	}

	return prods, clients, nil
}

// orderListKeyRegexp matches indexed order form keys, e.g. "item_variant-2" or
// "addon_amount-0".
var orderListKeyRegexp = regexp.MustCompile(`^(item|addon)_([a-z_]+)-(\d+)$`)

// parseOrderForm builds an order from the order form. Items and price addons
// come as indexed fields (`item_<field>-<idx>`, `addon_<field>-<idx>`), which
// former can't populate.
func parseOrderForm(r *http.Request) (*order.Order, error) {
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	f := r.PostForm

	ord := &order.Order{
		ClientID: strings.TrimSpace(f.Get("client_id")),
		Status:   order.StatusEnum(strings.TrimSpace(f.Get("status"))),
		Note:     f.Get("note"),
	}

	dates := []struct {
		key  string
		dest *time.Time
	}{
		{"issuance_date", &ord.Timeline.IssuanceDate},
		{"scheduled_date", &ord.Timeline.ScheduledDate},
		{"due_date", &ord.Timeline.DueDate},
		{"done_on", &ord.Timeline.DoneOn},
		{"shipped_on", &ord.Timeline.ShippedOn},
		{"resolved_on", &ord.Timeline.ResolvedOn},
	}
	for _, d := range dates {
		t, err := parseFormDate(f.Get(d.key))
		if err != nil {
			return nil, err
		}
		*d.dest = t
	}

	items := map[int]*order.Item{}
	addons := map[int]*order.PriceAddon{}

	for key, vals := range f {
		m := orderListKeyRegexp.FindStringSubmatch(key)
		if m == nil || len(vals) == 0 {
			continue
		}
		kind, field, val := m[1], m[2], strings.TrimSpace(vals[0])
		idx, err := strconv.Atoi(m[3])
		if err != nil {
			return nil, errs.ErrInvalidNumber
		}

		switch kind {
		case "item":
			it, ok := items[idx]
			if !ok {
				it = &order.Item{}
				items[idx] = it
			}
			switch field {
			case "id":
				it.ID = val
			case "product":
				it.Snapshot.ProductID = val
			case "variant":
				it.Snapshot.VariantID = val
			case "custom_price":
				if it.CustomUnitPrice, err = parseOptionalFloat(val); err != nil {
					return nil, err
				}
			case "quantity":
				if val == "" {
					continue
				}
				q, err := strconv.ParseUint(val, 10, 16)
				if err != nil {
					return nil, errs.ErrInvalidNumber
				}
				it.Quantity = uint16(q)
			}
		case "addon":
			a, ok := addons[idx]
			if !ok {
				a = &order.PriceAddon{}
				addons[idx] = a
			}
			switch field {
			case "kind":
				a.Kind = order.PriceAddonKindEnum(val)
			case "amount":
				if a.Amount, err = parseOptionalFloat(val); err != nil {
					return nil, err
				}
			case "is_percentage":
				a.IsPercentage = val == "on" || val == "true" || val == "1"
			}
		}
	}

	ord.Items = sortedByIndex(items)
	ord.PriceAddons = sortedByIndex(addons)

	return ord, nil
}

func sortedByIndex[T any](m map[int]*T) []T {
	idxs := make([]int, 0, len(m))
	for idx := range m {
		idxs = append(idxs, idx)
	}
	slices.SortFunc(idxs, cmp.Compare)

	out := make([]T, 0, len(idxs))
	for _, idx := range idxs {
		out = append(out, *m[idx])
	}
	return out
}

// moneyJunkRegexp matches everything but digits and the decimal point, e.g. the
// "E£ " prefix and thousands separators the money input mask adds.
var moneyJunkRegexp = regexp.MustCompile(`[^0-9.]`)

// parseOptionalFloat parses a (possibly money-masked, e.g. "E£ 1,250.50")
// number. An empty value yields 0.
func parseOptionalFloat(val string) (float64, error) {
	val = moneyJunkRegexp.ReplaceAllString(val, "")
	if val == "" {
		return 0, nil
	}
	n, err := strconv.ParseFloat(val, 64)
	if err != nil {
		return 0, errs.ErrInvalidFloat
	}
	return n, nil
}

// parseFormDate parses a date input value: either "yyyy-mm-dd" or RFC 3339.
// An empty value yields the zero time.
func parseFormDate(val string) (time.Time, error) {
	val = strings.TrimSpace(val)
	if val == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.DateOnly, val); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, val); err == nil {
		return t, nil
	}
	return time.Time{}, errs.ErrInvalidDate
}
