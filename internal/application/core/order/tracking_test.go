package order_test

import (
	"context"
	"testing"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	craftsmanID = "01J00000000000000000000005"
	item2ID     = "01J00000000000000000000021"
)

// trackedOrder is a storefront order with a made-to-order item and an
// in-stock item that held 1 unit at checkout.
func trackedOrder() *order.Order {
	ord := storefrontOrder()
	ord.Timeline.IssuanceDate = time.Now().Add(-time.Hour)
	ord.Items[0].Progress = order.ItemProgressNotStarted
	ord.Items = append(ord.Items, order.Item{
		ID: item2ID, Quantity: 1, Progress: order.ItemProgressNotStarted,
		Snapshot: order.ItemSnapshot{
			ProductID: prodID, ProductName: "Minimal Wallet", Category: product.Bags,
			VariantID: variantB, VariantName: "Brown", Price: 200, StockReserved: true,
		},
	})
	return ord
}

func savedArg(_ context.Context, _ string, ord *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
	return ord, nil
}

func expectMyOrder(d *deps, ord *order.Order) {
	d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
	d.repo.EXPECT().GetOrderByRef(mock.Anything, "ABCD1234").Return(ord, nil)
}

var heldB = []product.CheckoutLine{{VariantID: variantB, Quantity: 1, StockMode: product.InStock}}

func TestCancelMyOrder(t *testing.T) {
	t.Run("paid deposit goes to refund pending and stock goes back", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Deposit.Status = order.DepositConfirmed
		ord.Status = order.StatusConfirmed
		expectMyOrder(d, ord)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()

		got, err := d.svc.CancelMyOrder(t.Context(), customerClaims, "ABCD1234", "  wrong colour ")
		require.NoError(t, err)
		assert.Equal(t, order.StatusCanceled, got.Status)
		assert.Equal(t, order.CanceledByCustomer, got.CanceledBy)
		assert.Equal(t, order.DepositRefundPending, got.Deposit.Status)
		assert.False(t, got.Items[1].Snapshot.StockReserved, "stock is released once")
		assert.False(t, got.Timeline.ResolvedOn.IsZero())

		last := got.StatusHistory[len(got.StatusHistory)-1]
		assert.Equal(t, order.StatusCanceled, last.Status)
		assert.Equal(t, "wrong colour", last.Note)
		assert.Equal(t, customerClaims.ID, last.ByUserID)
	})

	t.Run("committed materials forfeit the deposit", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Deposit.Status = order.DepositConfirmed
		ord.MaterialsCommittedAt = time.Now()
		expectMyOrder(d, ord)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()

		got, err := d.svc.CancelMyOrder(t.Context(), customerClaims, "ABCD1234", "")
		require.NoError(t, err)
		assert.Equal(t, order.DepositForfeited, got.Deposit.Status)
	})

	t.Run("an unpaid deposit is dropped", func(t *testing.T) {
		d := newDeps(t)
		expectMyOrder(d, trackedOrder())
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()

		got, err := d.svc.CancelMyOrder(t.Context(), customerClaims, "ABCD1234", "")
		require.NoError(t, err)
		assert.Equal(t, order.DepositNone, got.Deposit.Status)
	})

	t.Run("not once crafting started", func(t *testing.T) {
		for _, p := range []order.ItemProgressEnum{order.ItemProgressPendingMaterials, order.ItemProgressCrafting, order.ItemProgressOnHold} {
			d := newDeps(t)
			ord := trackedOrder()
			ord.Items[0].Progress = p
			expectMyOrder(d, ord)
			_, err := d.svc.CancelMyOrder(t.Context(), customerClaims, "ABCD1234", "")
			assert.ErrorIs(t, err, order.ErrCannotCancel, p)
		}
	})

	t.Run("not once in progress", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Status = order.StatusInProgress
		expectMyOrder(d, ord)
		_, err := d.svc.CancelMyOrder(t.Context(), customerClaims, "ABCD1234", "")
		assert.ErrorIs(t, err, order.ErrCannotCancel)
	})

	t.Run("while designing", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Items[0].Progress = order.ItemProgressDesigning
		expectMyOrder(d, ord)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, mock.Anything).Return(nil)
		_, err := d.svc.CancelMyOrder(t.Context(), customerClaims, "ABCD1234", "")
		assert.NoError(t, err)
	})

	t.Run("someone else's order is not found", func(t *testing.T) {
		d := newDeps(t)
		other := trackedOrder()
		other.ClientID = otherCliID
		expectMyOrder(d, other)
		_, err := d.svc.CancelMyOrder(t.Context(), customerClaims, "ABCD1234", "")
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	})
}

func TestCancelOrder(t *testing.T) {
	t.Run("writers only", func(t *testing.T) {
		d := newDeps(t)
		for _, c := range []*jwtadapter.AccessClaims{nil, customerClaims, moderatorClaims} {
			_, err := d.svc.CancelOrder(t.Context(), c, orderID, "")
			assert.ErrorIs(t, err, errs.ErrForbidden)
		}
	})

	t.Run("staff can cancel in progress orders, same refund rules", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Status = order.StatusInProgress
		ord.Deposit.Status = order.DepositProofSubmitted
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()

		got, err := d.svc.CancelOrder(t.Context(), adminClaims, orderID, "out of leather")
		require.NoError(t, err)
		assert.Equal(t, order.CanceledByStaff, got.CanceledBy)
		assert.Equal(t, order.DepositRefundPending, got.Deposit.Status)
	})

	t.Run("not twice or once completed", func(t *testing.T) {
		for _, s := range []order.StatusEnum{order.StatusCanceled, order.StatusCompleted, order.StatusExpired} {
			d := newDeps(t)
			ord := trackedOrder()
			ord.Status = s
			d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
			_, err := d.svc.CancelOrder(t.Context(), craftsmanClaims, orderID, "")
			assert.ErrorIs(t, err, order.ErrCannotCancel, s)
		}
	})
}

func TestRecordRefund(t *testing.T) {
	t.Run("refunds a pending refund", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Status = order.StatusCanceled
		ord.Deposit.Status = order.DepositRefundPending
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.RecordRefund(t.Context(), adminClaims, orderID, &order.Refund{Amount: 300, Method: "instapay", Note: " ref 123 "})
		require.NoError(t, err)
		assert.Equal(t, order.DepositRefunded, got.Deposit.Status)
		require.Len(t, got.Refunds, 1)
		assert.Equal(t, order.RefundInstaPay, got.Refunds[0].Method)
		assert.Equal(t, "ref 123", got.Refunds[0].Note)
		assert.False(t, got.Refunds[0].Date.IsZero())
		assert.Equal(t, 300.0, got.RefundedAmount())
	})

	t.Run("needs a pending refund", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Deposit.Status = order.DepositConfirmed
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		_, err := d.svc.RecordRefund(t.Context(), adminClaims, orderID, &order.Refund{Amount: 300, Method: order.RefundCash})
		assert.ErrorIs(t, err, order.ErrDepositClosed)
	})

	t.Run("validates the refund", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Deposit.Status = order.DepositRefundPending
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		_, err := d.svc.RecordRefund(t.Context(), adminClaims, orderID, &order.Refund{Amount: 0, Method: "GOLD"})
		requireFieldErr(t, err, "Amount")
		requireFieldErr(t, err, "Method")
	})
}

func TestMaterialsCommitted(t *testing.T) {
	t.Run("set and clear by hand", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil).Once()
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.SetMaterialsCommitted(t.Context(), adminClaims, orderID, true)
		require.NoError(t, err)
		assert.True(t, got.MaterialsCommitted())

		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(got, nil).Once()
		got, err = d.svc.SetMaterialsCommitted(t.Context(), adminClaims, orderID, false)
		require.NoError(t, err)
		assert.False(t, got.MaterialsCommitted())
	})

	t.Run("status in progress commits them", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)

		input := newInput(variantA, variantB)
		input.Items[0].ID, input.Items[1].ID = itemID, item2ID
		input.Status = order.StatusInProgress
		got, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, input)
		require.NoError(t, err)
		assert.True(t, got.MaterialsCommitted())
	})
}

func TestUpdateOrderStatusHistory(t *testing.T) {
	edit := func(status order.StatusEnum) *order.Order {
		input := newInput(variantA, variantB)
		input.Items[0].ID, input.Items[1].ID = itemID, item2ID
		input.Status = status
		return input
	}

	t.Run("records status changes", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.UpdateOrderByID(t.Context(), craftsmanClaims, orderID, edit(order.StatusConfirmed))
		require.NoError(t, err)
		require.Len(t, got.StatusHistory, 2, "seeds the legacy order's initial status")
		assert.Equal(t, order.StatusPendingConfirmation, got.StatusHistory[0].Status)
		assert.Equal(t, order.StatusConfirmed, got.StatusHistory[1].Status)
		assert.Equal(t, craftsmanClaims.ID, got.StatusHistory[1].ByUserID)
	})

	t.Run("no entry when the status stays", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, edit(order.StatusPendingConfirmation))
		require.NoError(t, err)
		assert.Empty(t, got.StatusHistory)
	})

	t.Run("canceling from the edit form follows the cancel rules", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Deposit.Status = order.DepositConfirmed
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()

		got, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, edit(order.StatusCanceled))
		require.NoError(t, err)
		assert.Equal(t, order.StatusCanceled, got.Status)
		assert.Equal(t, order.CanceledByStaff, got.CanceledBy)
		assert.Equal(t, order.DepositRefundPending, got.Deposit.Status)
	})

	t.Run("a canceled order can't be reopened", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Status = order.StatusCanceled
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)

		_, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, edit(order.StatusConfirmed))
		requireFieldErr(t, err, "Status")
	})

	t.Run("dropping a held item gives its stock back", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		d.prods.EXPECT().ReleaseStock(mock.Anything, heldB).Return(nil).Once()

		input := newInput(variantA)
		input.Items[0].ID = itemID
		input.Status = order.StatusPendingConfirmation
		_, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, input)
		require.NoError(t, err)
	})
}

func TestUpdateItemProgress(t *testing.T) {
	assigned := func() *order.Order {
		ord := trackedOrder()
		ord.Items[0].CraftsmanID = craftsmanClaims.ID
		return ord
	}

	t.Run("the assigned craftsman moves it along and commits materials", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(assigned(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.UpdateItemProgress(t.Context(), craftsmanClaims, orderID, itemID, order.ItemProgressPendingMaterials)
		require.NoError(t, err)
		assert.Equal(t, order.ItemProgressPendingMaterials, got.Items[0].Progress)
		assert.True(t, got.MaterialsCommitted())
	})

	t.Run("designing doesn't commit materials", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(assigned(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.UpdateItemProgress(t.Context(), craftsmanClaims, orderID, itemID, order.ItemProgressDesigning)
		require.NoError(t, err)
		assert.False(t, got.MaterialsCommitted())
	})

	t.Run("other craftsmen and moderators can't", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(assigned(), nil)
		other := &jwtadapter.AccessClaims{ID: "other", Craftsman: &user.Craftsman{}}
		for _, c := range []*jwtadapter.AccessClaims{other, moderatorClaims} {
			_, err := d.svc.UpdateItemProgress(t.Context(), c, orderID, itemID, order.ItemProgressCrafting)
			assert.ErrorIs(t, err, errs.ErrForbidden)
		}
		// Nor anyone on an unassigned item but admins.
		_, err := d.svc.UpdateItemProgress(t.Context(), craftsmanClaims, orderID, item2ID, order.ItemProgressCrafting)
		assert.ErrorIs(t, err, errs.ErrForbidden)

		_, err = d.svc.UpdateItemProgress(t.Context(), customerClaims, orderID, itemID, order.ItemProgressCrafting)
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("admins can update any item", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(assigned(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(savedArg)
		_, err := d.svc.UpdateItemProgress(t.Context(), adminClaims, orderID, item2ID, order.ItemProgressDone)
		require.NoError(t, err)
	})

	t.Run("bad progress, unknown item, closed order", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(assigned(), nil).Twice()
		_, err := d.svc.UpdateItemProgress(t.Context(), adminClaims, orderID, itemID, "POLISHING")
		assert.ErrorIs(t, err, order.ErrInvalidProgress)
		_, err = d.svc.UpdateItemProgress(t.Context(), adminClaims, orderID, unknownID, order.ItemProgressDone)
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

		closed := assigned()
		closed.Status = order.StatusCanceled
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(closed, nil).Once()
		_, err = d.svc.UpdateItemProgress(t.Context(), adminClaims, orderID, itemID, order.ItemProgressDone)
		assert.ErrorIs(t, err, order.ErrOrderClosed)
	})
}

func TestAssignItemCraftsman(t *testing.T) {
	t.Run("admins only", func(t *testing.T) {
		d := newDeps(t)
		for _, c := range []*jwtadapter.AccessClaims{nil, customerClaims, moderatorClaims, craftsmanClaims} {
			_, err := d.svc.AssignItemCraftsman(t.Context(), c, orderID, itemID, craftsmanID)
			assert.ErrorIs(t, err, errs.ErrForbidden)
		}
	})

	t.Run("assigns a craftsman", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.users.EXPECT().GetUserByID(mock.Anything, craftsmanID).Return(&user.User{ID: craftsmanID, Craftsman: &user.Craftsman{}}, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)

		got, err := d.svc.AssignItemCraftsman(t.Context(), adminClaims, orderID, itemID, craftsmanID)
		require.NoError(t, err)
		assert.Equal(t, craftsmanID, got.Items[0].CraftsmanID)
	})

	t.Run("rejects non-craftsmen", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(trackedOrder(), nil)
		d.users.EXPECT().GetUserByID(mock.Anything, craftsmanID).Return(&user.User{ID: craftsmanID}, nil)
		_, err := d.svc.AssignItemCraftsman(t.Context(), adminClaims, orderID, itemID, craftsmanID)
		assert.ErrorIs(t, err, order.ErrNotCraftsman)
	})

	t.Run("unassigns", func(t *testing.T) {
		d := newDeps(t)
		ord := trackedOrder()
		ord.Items[0].CraftsmanID = craftsmanID
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(savedArg)
		got, err := d.svc.AssignItemCraftsman(t.Context(), adminClaims, orderID, itemID, "")
		require.NoError(t, err)
		assert.Empty(t, got.Items[0].CraftsmanID)
	})
}

func TestGetMyWork(t *testing.T) {
	t.Run("craftsmen only", func(t *testing.T) {
		d := newDeps(t)
		for _, c := range []*jwtadapter.AccessClaims{nil, customerClaims, adminClaims} {
			_, err := d.svc.GetMyWork(t.Context(), c)
			assert.ErrorIs(t, err, errs.ErrForbidden)
		}
	})

	t.Run("open orders only", func(t *testing.T) {
		d := newDeps(t)
		open, done, canceled := trackedOrder(), trackedOrder(), trackedOrder()
		done.Status, canceled.Status = order.StatusCompleted, order.StatusCanceled
		d.repo.EXPECT().GetOrdersByCraftsmanID(mock.Anything, craftsmanClaims.ID).Return([]order.Order{*open, *done, *canceled}, nil)

		got, err := d.svc.GetMyWork(t.Context(), craftsmanClaims)
		require.NoError(t, err)
		assert.Len(t, got, 1)
	})
}

func TestStorefrontOrderTracking(t *testing.T) {
	d := newDeps(t)
	expectCheckout(d)
	d.prods.EXPECT().ReserveStock(mock.Anything, mock.Anything).Return(nil)
	d.counter.EXPECT().NextOrderNumber(mock.Anything).Return(uint(1), nil)
	d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).RunAndReturn(returnArg)
	d.carts.EXPECT().Clear(mock.Anything, customerClaims).Return(nil)

	ord, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
	require.NoError(t, err)
	assert.False(t, ord.Items[0].Snapshot.StockReserved, "made to order")
	assert.True(t, ord.Items[1].Snapshot.StockReserved, "in stock")
	require.Len(t, ord.StatusHistory, 1)
	assert.Equal(t, order.StatusPendingConfirmation, ord.StatusHistory[0].Status)
}
