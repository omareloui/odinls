package order_test

import (
	"bytes"
	"testing"

	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func eventNames(evs []events.Event) []string {
	names := make([]string, len(evs))
	for i, e := range evs {
		names[i] = e.EventName()
	}
	return names
}

func TestOrderEvents(t *testing.T) {
	t.Run("deposit actions", func(t *testing.T) {
		d := newDeps(t)
		ord := storefrontOrder()
		ord.Deposit.Status = order.DepositProofSubmitted
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)
		_, err := d.svc.RejectDepositProof(t.Context(), adminClaims, orderID, "blurry")
		require.NoError(t, err)

		ord.Deposit.Status = order.DepositProofSubmitted
		_, err = d.svc.ConfirmDeposit(t.Context(), adminClaims, orderID)
		require.NoError(t, err)

		evs := d.events.Events()
		assert.Equal(t, []string{"order.deposit_rejected", "order.deposit_received"}, eventNames(evs))
		assert.Equal(t, order.StatusConfirmed, evs[1].(order.DepositReceived).Order.Status)
	})

	t.Run("proof upload", func(t *testing.T) {
		d := newDeps(t)
		expectMyOrder(d, storefrontOrder())
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storefrontOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		_, err := d.svc.AddPaymentProof(t.Context(), customerClaims, "ABCD1234", bytes.NewReader(pngHeader), "")
		require.NoError(t, err)
		assert.Equal(t, []string{"order.proof_uploaded"}, eventNames(d.events.Events()))
	})

	t.Run("staff edit status change", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		input := newInput(variantA, variantB)
		input.Items[0].ID, input.Items[1].ID = itemID, item2ID
		input.Status = order.StatusInProgress
		_, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, input)
		require.NoError(t, err)

		evs := d.events.Events()
		require.Equal(t, []string{"order.status_changed"}, eventNames(evs))
		assert.Equal(t, order.StatusPendingConfirmation, evs[0].(order.StatusChanged).From)
	})

	t.Run("staff edit without a status change is quiet", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		input := newInput(variantA, variantB)
		input.Items[0].ID, input.Items[1].ID = itemID, item2ID
		input.Status = order.StatusPendingConfirmation
		_, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, input)
		require.NoError(t, err)
		assert.Empty(t, d.events.Events())
	})

	t.Run("cancels, from anywhere, and refunds", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Deposit.Status = order.DepositConfirmed
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()
		_, err := d.svc.CancelOrder(t.Context(), adminClaims, orderID, "")
		require.NoError(t, err)

		_, err = d.svc.RecordRefund(t.Context(), adminClaims, orderID, &order.Refund{Amount: 300, Method: order.RefundCash})
		require.NoError(t, err)

		evs := d.events.Events()
		assert.Equal(t, []string{"order.canceled", "order.refund_recorded"}, eventNames(evs))
		assert.Equal(t, 300.0, evs[1].(order.RefundRecorded).Refund.Amount)
	})

	t.Run("edit form cancel", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()
		input := newInput(variantA, variantB)
		input.Items[0].ID, input.Items[1].ID = itemID, item2ID
		input.Status = order.StatusCanceled
		_, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, input)
		require.NoError(t, err)
		assert.Equal(t, []string{"order.canceled"}, eventNames(d.events.Events()))
	})

	t.Run("customer cancel", func(t *testing.T) {
		d := newDeps(t)
		expectMyOrder(d, trackedOrder())
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()
		_, err := d.svc.CancelMyOrder(t.Context(), customerClaims, "ABCD1234", "changed my mind")
		require.NoError(t, err)
		assert.Equal(t, []string{"order.canceled"}, eventNames(d.events.Events()))
	})

	t.Run("nothing on failed saves", func(t *testing.T) {
		d := newDeps(t)
		ord := storefrontOrder()
		ord.Deposit.Status = order.DepositProofSubmitted
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).Return(nil, assert.AnError)
		_, err := d.svc.ConfirmDeposit(t.Context(), adminClaims, orderID)
		require.Error(t, err)
		assert.Empty(t, d.events.Events())
	})
}
