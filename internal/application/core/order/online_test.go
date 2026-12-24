package order_test

import (
	"testing"
	"time"

	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const paymentID = "01J00000000000000000000017"

func TestOnlineAmount(t *testing.T) {
	t.Run("awaiting deposit can pay the deposit or the whole order", func(t *testing.T) {
		ord := storefrontOrder()
		amount, ok := ord.OnlineAmount(order.PurposeDeposit)
		assert.True(t, ok)
		assert.Equal(t, 300.0, amount)
		amount, ok = ord.OnlineAmount(order.PurposeFull)
		assert.True(t, ok)
		assert.Equal(t, 600.0, amount)
	})

	t.Run("a proof under review or a paid deposit can't be paid again", func(t *testing.T) {
		for _, st := range []order.DepositStatusEnum{order.DepositProofSubmitted, order.DepositConfirmed} {
			ord := storefrontOrder()
			ord.Deposit.Status = st
			assert.False(t, ord.OnlinePayable(order.PurposeDeposit), st)
			assert.False(t, ord.OnlinePayable(order.PurposeFull), st)
		}
	})

	t.Run("no deposit: only the whole order", func(t *testing.T) {
		ord := storefrontOrder()
		ord.Deposit = order.Deposit{Status: order.DepositNone}
		assert.False(t, ord.OnlinePayable(order.PurposeDeposit))
		assert.True(t, ord.OnlinePayable(order.PurposeFull))
	})

	t.Run("closed or in progress orders can't be paid online", func(t *testing.T) {
		for _, st := range []order.StatusEnum{order.StatusCanceled, order.StatusInProgress, order.StatusCompleted} {
			ord := storefrontOrder()
			ord.Status = st
			assert.False(t, ord.OnlinePayable(order.PurposeDeposit), st)
			assert.False(t, ord.OnlinePayable(order.PurposeFull), st)
		}
	})
}

func onlineDeposit() *order.OnlinePayment {
	return &order.OnlinePayment{
		OrderID: orderID, PaymentID: paymentID, Provider: "PAYMOB",
		Purpose: order.PurposeDeposit, Amount: 300, At: time.Now(),
	}
}

func TestRecordOnlinePayment(t *testing.T) {
	t.Run("a deposit confirms the deposit and the order", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storefrontOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.RecordOnlinePayment(t.Context(), onlineDeposit())
		require.NoError(t, err)
		assert.Equal(t, order.DepositConfirmed, got.Deposit.Status)
		assert.Equal(t, order.StatusConfirmed, got.Status)
		assert.Equal(t, 300.0, got.PaidOnline())
		assert.True(t, got.HasPayment(paymentID))
		assert.Equal(t, "PAYMOB", got.ReceivedAmounts[0].Provider)
		assert.Equal(t, 300.0, got.BalanceDue(), "the balance stays cash on delivery")

		evs := d.events.Events()
		require.Len(t, evs, 1)
		assert.Equal(t, order.PaidOnline{Order: got, Amount: 300, Purpose: order.PurposeDeposit}, evs[0])
	})

	t.Run("a full payment leaves nothing to pay on delivery", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storefrontOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)

		in := onlineDeposit()
		in.Purpose, in.Amount = order.PurposeFull, 600
		got, err := d.svc.RecordOnlinePayment(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, order.PaymentOnline, got.PaymentMethod)
		assert.Equal(t, order.DepositConfirmed, got.Deposit.Status)
		assert.Zero(t, got.BalanceDue())
	})

	t.Run("a repeated payment is a no-op", func(t *testing.T) {
		d := newDeps(t)
		ord := storefrontOrder()
		ord.Deposit.Status = order.DepositConfirmed
		ord.ReceivedAmounts = []order.ReceivedAmount{{Amount: 300, Date: time.Now(), PaymentID: paymentID}}
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)

		got, err := d.svc.RecordOnlinePayment(t.Context(), onlineDeposit())
		require.NoError(t, err)
		assert.Same(t, ord, got)
		assert.Empty(t, d.events.Events())
	})

	t.Run("canceled orders and short amounts aren't applicable", func(t *testing.T) {
		d := newDeps(t)
		canceled := storefrontOrder()
		canceled.Status = order.StatusCanceled
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(canceled, nil).Once()
		_, err := d.svc.RecordOnlinePayment(t.Context(), onlineDeposit())
		assert.ErrorIs(t, err, order.ErrPaymentNotApplicable)

		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storefrontOrder(), nil).Once()
		short := onlineDeposit()
		short.Amount = 200
		_, err = d.svc.RecordOnlinePayment(t.Context(), short)
		assert.ErrorIs(t, err, order.ErrPaymentNotApplicable)
	})
}

func TestOnlineRefundDue(t *testing.T) {
	paidInFull := func() *order.Order {
		ord := storefrontOrder()
		ord.Deposit.Status = order.DepositConfirmed
		ord.PaymentMethod = order.PaymentOnline
		ord.ReceivedAmounts = []order.ReceivedAmount{{Amount: 600, Date: time.Now(), PaymentID: paymentID}}
		return ord
	}

	t.Run("open orders owe nothing", func(t *testing.T) {
		assert.Zero(t, paidInFull().OnlineRefundDue())
	})

	t.Run("canceled before materials: everything", func(t *testing.T) {
		ord := paidInFull()
		ord.Status = order.StatusCanceled
		ord.Deposit.Status = order.DepositRefundPending
		assert.Equal(t, 600.0, ord.OnlineRefundDue())
	})

	t.Run("forfeited deposit keeps the deposit, refunds the rest", func(t *testing.T) {
		ord := paidInFull()
		ord.Status = order.StatusCanceled
		ord.Deposit.Status = order.DepositForfeited
		assert.Equal(t, 300.0, ord.OnlineRefundDue())
	})

	t.Run("manual payments aren't refunded online", func(t *testing.T) {
		ord := storefrontOrder()
		ord.Status = order.StatusCanceled
		ord.Deposit.Status = order.DepositRefundPending
		ord.ReceivedAmounts = []order.ReceivedAmount{{Amount: 300, Date: time.Now()}}
		assert.Zero(t, ord.OnlineRefundDue())
	})
}

func TestRecordOnlineRefund(t *testing.T) {
	canceledOnlineDeposit := func() *order.Order {
		ord := storefrontOrder()
		ord.Status = order.StatusCanceled
		ord.Deposit.Status = order.DepositRefundPending
		ord.ReceivedAmounts = []order.ReceivedAmount{{Amount: 300, Date: time.Now(), PaymentID: paymentID}}
		return ord
	}
	refund := func() *order.Refund {
		return &order.Refund{Amount: 300, PaymentID: paymentID, ProviderRef: "rf_1"}
	}

	t.Run("settles the refund-pending deposit", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(canceledOnlineDeposit(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.RecordOnlineRefund(t.Context(), orderID, refund())
		require.NoError(t, err)
		assert.Equal(t, order.DepositRefunded, got.Deposit.Status)
		require.Len(t, got.Refunds, 1)
		assert.Equal(t, order.RefundOnline, got.Refunds[0].Method)
		assert.Zero(t, got.OnlineRefundDue())
		require.Len(t, d.events.Events(), 1)
	})

	t.Run("a refund already recorded is a no-op", func(t *testing.T) {
		d := newDeps(t)
		ord := canceledOnlineDeposit()
		ord.Refunds = []order.Refund{{Amount: 300, Method: order.RefundOnline, ProviderRef: "rf_1"}}
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)

		got, err := d.svc.RecordOnlineRefund(t.Context(), orderID, refund())
		require.NoError(t, err)
		assert.Len(t, got.Refunds, 1)
		assert.Empty(t, d.events.Events())
	})

	t.Run("staff can't record a manual refund of money paid online", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(canceledOnlineDeposit(), nil)
		_, err := d.svc.RecordRefund(t.Context(), adminClaims, orderID, &order.Refund{Amount: 300, Method: order.RefundCash})
		assert.ErrorIs(t, err, order.ErrDepositClosed)
	})
}

func TestStaffEditKeepsOnlinePayments(t *testing.T) {
	d := newDeps(t)
	curr := storefrontOrder()
	curr.ReceivedAmounts = []order.ReceivedAmount{{Amount: 300, Date: time.Now(), PaymentID: paymentID, Provider: "STRIPE"}}
	d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(curr, nil)
	d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)

	in := newInput()
	in.Items = []order.Item{{ID: itemID, Quantity: 2, Snapshot: order.ItemSnapshot{VariantID: variantA}}}
	// The form only carries the amounts staff recorded by hand.
	in.ReceivedAmounts = []order.ReceivedAmount{{Amount: 100, Date: time.Now()}}
	got, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, in)
	require.NoError(t, err)
	require.Len(t, got.ReceivedAmounts, 2)
	assert.Equal(t, paymentID, got.ReceivedAmounts[0].PaymentID)
	assert.False(t, got.ReceivedAmounts[1].Online())
}
