package order_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/errs"
)

func TestWritesRunInATransaction(t *testing.T) {
	writes := map[string]func(d *deps) error{
		"UpdateOrderByID": func(d *deps) error {
			_, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, newInput())
			return err
		},
		"ConfirmDeposit": func(d *deps) error {
			_, err := d.svc.ConfirmDeposit(t.Context(), adminClaims, orderID)
			return err
		},
		"RejectDepositProof": func(d *deps) error {
			_, err := d.svc.RejectDepositProof(t.Context(), adminClaims, orderID, "")
			return err
		},
		"SetDepositPercent": func(d *deps) error {
			_, err := d.svc.SetDepositPercent(t.Context(), adminClaims, orderID, 50)
			return err
		},
		"CancelOrder": func(d *deps) error {
			_, err := d.svc.CancelOrder(t.Context(), adminClaims, orderID, "")
			return err
		},
		"RecordRefund": func(d *deps) error {
			_, err := d.svc.RecordRefund(t.Context(), adminClaims, orderID, &order.Refund{Amount: 10})
			return err
		},
		"SetMaterialsCommitted": func(d *deps) error {
			_, err := d.svc.SetMaterialsCommitted(t.Context(), adminClaims, orderID, true)
			return err
		},
		"UpdateItemProgress": func(d *deps) error {
			_, err := d.svc.UpdateItemProgress(t.Context(), adminClaims, orderID, itemID, order.ItemProgressNotStarted)
			return err
		},
		"RecordOnlinePayment": func(d *deps) error {
			_, err := d.svc.RecordOnlinePayment(t.Context(), &order.OnlinePayment{
				OrderID: orderID, PaymentID: "p", Purpose: order.PurposeDeposit, Amount: 10,
			})
			return err
		},
		"RecordOnlineRefund": func(d *deps) error {
			_, err := d.svc.RecordOnlineRefund(t.Context(), orderID, &order.Refund{Amount: 10, PaymentID: "p", ProviderRef: "r"})
			return err
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			d := newDeps(t)
			d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(nil, errs.ErrDocumentNotFound)
			assert.ErrorIs(t, write(d), errs.ErrDocumentNotFound)
			assert.Equal(t, 1, d.tx.Calls(), "the read and the write share one transaction")
		})
	}
}

func TestEventsWaitForTheCommit(t *testing.T) {
	expect := func(d *deps) {
		ord := storefrontOrder()
		ord.Deposit = order.Deposit{Percent: 50, Amount: 300, Status: order.DepositProofSubmitted}
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)
	}

	t.Run("published once the caller's transaction commits", func(t *testing.T) {
		d := newDeps(t)
		expect(d)
		err := d.tx.WithinTx(t.Context(), func(ctx context.Context) error {
			_, err := d.svc.ConfirmDeposit(ctx, adminClaims, orderID)
			require.NoError(t, err)
			assert.Empty(t, d.events.Events(), "not before the commit")
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"order.deposit_received"}, eventNames(d.events.Events()))
		assert.Equal(t, 1, d.tx.Calls(), "the service joined the caller's transaction")
	})

	t.Run("dropped when the caller's transaction rolls back", func(t *testing.T) {
		d := newDeps(t)
		expect(d)
		err := d.tx.WithinTx(t.Context(), func(ctx context.Context) error {
			_, err := d.svc.ConfirmDeposit(ctx, adminClaims, orderID)
			require.NoError(t, err)
			return assert.AnError
		})
		require.ErrorIs(t, err, assert.AnError)
		assert.Empty(t, d.events.Events())
	})
}
