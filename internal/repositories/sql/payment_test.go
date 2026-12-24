package sql

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/payment"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
)

func TestPayments(t *testing.T) {
	tr := newTestRepo(t)
	o := tr.order(tr.client().ID)

	newPayment := func() *payment.Payment {
		t.Helper()
		p, err := tr.CreatePayment(tr.ctx, &payment.Payment{
			OrderID: o.ID, OrderRef: o.Ref, Provider: payment.ProviderPaymob, Purpose: order.PurposeDeposit,
			Amount: 60, Currency: payment.Currency, Status: payment.StatusPending, SessionRef: "sess",
		})
		require.NoError(t, err)
		return p
	}

	p1 := newPayment()
	assert.True(t, ids.Valid(p1.ID))
	assert.Empty(t, p1.ProviderRef)
	assert.True(t, p1.PaidAt.IsZero())
	p2 := newPayment()

	list, err := tr.GetPaymentsByOrderID(tr.ctx, o.ID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, p2.ID, list[0].ID, "newest first")

	now := time.Now()
	p1.Status = payment.StatusRefunded
	p1.ProviderRef = "txn-1"
	p1.PaidAt = now
	p1.RefundedAmount = 30
	p1.Refunds = []payment.Refund{{Amount: 10, ProviderRef: "r1", At: now}, {Amount: 20, ProviderRef: "r2", At: now}}
	got, err := tr.UpdatePayment(tr.ctx, p1)
	require.NoError(t, err)
	assert.Equal(t, "txn-1", got.ProviderRef)
	assert.False(t, got.PaidAt.IsZero())
	assert.Equal(t, p1.CreatedAt, got.CreatedAt)
	require.Len(t, got.Refunds, 2)
	assert.Equal(t, "r2", got.Refunds[1].ProviderRef)
	assert.Equal(t, 30.0, got.Refundable())

	// A provider's payment counts once.
	p2.ProviderRef = "txn-1"
	_, err = tr.UpdatePayment(tr.ctx, p2)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)
	p2.Provider = payment.ProviderFawry
	_, err = tr.UpdatePayment(tr.ctx, p2)
	assert.NoError(t, err, "refs are per provider")

	_, err = tr.CreatePayment(tr.ctx, &payment.Payment{OrderID: ids.New(), Provider: payment.ProviderPaymob, Status: payment.StatusPending})
	assert.ErrorIs(t, err, errs.ErrInvalidID, "unknown order")
	_, err = tr.GetPaymentByID(tr.ctx, ids.New())
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.UpdatePayment(tr.ctx, &payment.Payment{ID: ids.New(), OrderID: o.ID})
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.GetPaymentsByOrderID(tr.ctx, "bad")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
}
