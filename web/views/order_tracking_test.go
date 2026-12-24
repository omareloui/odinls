package views

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/a-h/templ"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func render(t *testing.T, c templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, c.Render(context.Background(), &buf))
	return buf.String()
}

func trackingOrder() *order.Order {
	return &order.Order{
		ID: "665dbe5ac352603c7e73da4f", Ref: "ABCD1234",
		Status: order.StatusConfirmed,
		Items: []order.Item{{
			ID: "i1", Quantity: 1, Progress: order.ItemProgressNotStarted, CraftsmanID: "c",
			Snapshot: order.ItemSnapshot{ProductName: "Wallet", VariantName: "Black", Price: 300, Options: map[string]string{"b": "2", "a": "1"}},
		}},
		Deposit:  order.Deposit{Amount: 150, Percent: 50, Status: order.DepositConfirmed},
		Timeline: order.Timeline{IssuanceDate: time.Now()},
	}
}

func TestOrderCancelPanel(t *testing.T) {
	o := trackingOrder()
	assert.Contains(t, render(t, OrderCancelPanel(o, "")), "will be refunded in full")

	o.MaterialsCommittedAt = time.Now()
	html := render(t, OrderCancelPanel(o, ""))
	assert.Contains(t, html, "non-refundable")
	assert.Contains(t, html, "/account/orders/ABCD1234/cancel")
}

func TestOrderCardTracking(t *testing.T) {
	o := trackingOrder()
	o.Status = order.StatusCanceled
	o.CanceledBy = order.CanceledByCustomer
	o.Deposit.Status = order.DepositRefundPending
	html := render(t, Order(o))
	assert.Contains(t, html, "Record refund")
	assert.Contains(t, html, "Canceled by the customer")
	assert.NotContains(t, html, "Manage pieces", "closed orders can't be worked on")
	assert.NotContains(t, html, "Cancel order")
}

func TestOrderItemsEditor(t *testing.T) {
	o := trackingOrder()
	admin := &jwtadapter.AccessClaims{ID: "a", Role: user.Admin}
	html := render(t, OrderItemsEditor(admin, o, []user.User{{ID: "c", Name: user.Name{First: "Sam", Last: "Hide"}}}, ""))
	assert.Contains(t, html, "/items/i1/craftsman")
	assert.Contains(t, html, "/items/i1/progress")

	other := &jwtadapter.AccessClaims{ID: "x", Craftsman: &user.Craftsman{}}
	html = render(t, OrderItemsEditor(other, o, nil, ""))
	assert.NotContains(t, html, "/items/i1/progress")
	assert.Contains(t, html, "Assigned to another craftsman")
}

func TestWorkOrderCard(t *testing.T) {
	me := &jwtadapter.AccessClaims{ID: "c", Craftsman: &user.Craftsman{}}
	html := render(t, WorkOrderCard(me, trackingOrder(), ""))
	assert.Contains(t, html, `&#34;view&#34;: &#34;work&#34;`)
	assert.Regexp(t, `a: 1.*b: 2`, html)
}
