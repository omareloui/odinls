package views

import (
	"bytes"
	"context"
	"testing"

	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckoutPayChoice(t *testing.T) {
	d := &CheckoutData{
		Pay:     OnlinePay{Providers: []payment.ProviderEnum{payment.ProviderPaymob, payment.ProviderStripe}},
		Summary: CheckoutSummary{Subtotal: 600, Deposit: order.Deposit{Amount: 300, Status: order.DepositAwaiting}},
	}
	render := func() string {
		var b bytes.Buffer
		require.NoError(t, checkoutSummary(d).Render(context.Background(), &b))
		return b.String()
	}

	html := render()
	assert.Contains(t, html, `name="pay_with" value="PAYMOB"`)
	assert.Contains(t, html, `name="pay_with" value="STRIPE"`)
	assert.Contains(t, html, "No, I'll transfer the deposit")
	assert.NotContains(t, html, `name="pay_for"`, "what to pay shows once a provider is picked")

	d.PayWith = string(payment.ProviderPaymob)
	html = render()
	assert.Contains(t, html, `name="pay_for" value="DEPOSIT"`)
	assert.Contains(t, html, `name="pay_for" value="FULL"`)
	assert.Contains(t, html, "Place order and pay")
}

func TestOnlinePayOffers(t *testing.T) {
	o := &order.Order{
		Status:  order.StatusPendingConfirmation,
		Items:   []order.Item{{Quantity: 1, Snapshot: order.ItemSnapshot{Price: 500}}},
		Deposit: order.Deposit{Amount: 250, Status: order.DepositAwaiting},
	}
	assert.False(t, OnlinePay{}.Offers(o), "no providers")
	pay := OnlinePay{Providers: []payment.ProviderEnum{payment.ProviderFawry}}
	assert.True(t, pay.Offers(o))
	o.Deposit.Status = order.DepositProofSubmitted
	assert.False(t, pay.Offers(o), "a proof is under review")
}
