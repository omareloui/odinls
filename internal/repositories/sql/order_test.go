package sql

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

func TestOrderRoundTrip(t *testing.T) {
	tr := newTestRepo(t)
	c := tr.client()
	now := time.Now()
	addr := address("Home", true)

	o := tr.order(c.ID, func(o *order.Order) {
		o.Number = 42
		o.CustomerName, o.CustomerEmail, o.CustomerPhone = "Ada", "ada@example.com", "0100"
		o.Note = "gift wrap"
		o.Source = order.SourceStorefront
		o.PaymentMethod = order.PaymentOnline
		o.ShippingMethod = shipping.Delivery
		o.ShippingAddress = &addr
		o.ShippingDays = 3
		o.Deposit = order.Deposit{Percent: 50, Amount: 60, Status: order.DepositAwaiting, RejectionNote: "blurry"}
		o.CheckoutToken = "tok-1"
		o.CanceledBy = ""
		o.MaterialsCommittedAt = now
		o.Timeline.DueDate = now.Add(72 * time.Hour)
		o.Items[0].Snapshot.Options = map[string]string{"color": "black"}
		o.Items[0].Snapshot.Personalization = []product.PersonalizationValue{{Key: "initials", Label: "Initials", Value: "AL", Surcharge: 20}}
		o.Items[0].Snapshot.Surcharge = 20
		o.Items[0].Snapshot.TimeToCraft = 2 * time.Hour
		o.Items[0].Snapshot.StockReserved = true
		o.Items = append(o.Items, order.Item{
			Quantity: 2, CustomUnitPrice: 80,
			Snapshot: order.ItemSnapshot{Custom: true, ProductName: "Custom belt", Category: product.Wallets, Price: 90},
		})
		o.PriceAddons = []order.PriceAddon{{Kind: order.PriceAddonKindShipping, Amount: 50}, {Kind: order.PriceAddonKindDiscount, Amount: 10, IsPercentage: true}}
		o.ReceivedAmounts = []order.ReceivedAmount{{Amount: 60, Date: now, PaymentID: ids.New(), Provider: "PAYMOB"}, {Amount: 5, Date: now}}
		o.Refunds = []order.Refund{{Amount: 5, Date: now, Method: order.RefundCash, Note: "change", ByUserID: "staff"}}
		o.StatusHistory = []order.StatusChange{{Status: order.StatusPendingConfirmation, At: now, ByUserID: "u", Note: "placed"}}
		o.PaymentProofs = []order.Proof{{ID: ids.New(), FileKey: "proofs/a.png", ContentType: "image/png", UploadedAt: now}}
	})

	assert.True(t, ids.Valid(o.ID))
	assert.EqualValues(t, 42, o.Number)
	assert.Equal(t, "Ada", o.CustomerName)
	assert.Equal(t, order.SourceStorefront, o.Source)
	require.NotNil(t, o.ShippingAddress)
	assert.Equal(t, addr, *o.ShippingAddress)
	assert.Equal(t, order.Deposit{Percent: 50, Amount: 60, Status: order.DepositAwaiting, RejectionNote: "blurry"}, o.Deposit)
	assert.Equal(t, "tok-1", o.CheckoutToken)
	assert.Equal(t, sqldb.Norm(now), o.MaterialsCommittedAt)
	assert.False(t, o.Timeline.IssuanceDate.IsZero())
	assert.True(t, o.Timeline.ScheduledDate.IsZero())
	assert.Equal(t, sqldb.Norm(now.Add(72*time.Hour)), o.Timeline.DueDate)

	require.Len(t, o.Items, 2)
	it := o.Items[0]
	assert.True(t, ids.Valid(it.ID), "items get ids")
	assert.Equal(t, order.ItemProgressNotStarted, it.Progress)
	assert.Equal(t, map[string]string{"color": "black"}, it.Snapshot.Options)
	assert.Equal(t, "AL", it.Snapshot.Personalization[0].Value)
	assert.Equal(t, 2*time.Hour, it.Snapshot.TimeToCraft)
	assert.True(t, it.Snapshot.StockReserved)
	assert.True(t, o.Items[1].Snapshot.Custom)
	assert.Empty(t, o.Items[1].Snapshot.VariantID)
	assert.Equal(t, 80.0, o.Items[1].CustomUnitPrice)

	assert.Len(t, o.PriceAddons, 2)
	assert.True(t, o.PriceAddons[1].IsPercentage)
	require.Len(t, o.ReceivedAmounts, 2)
	assert.True(t, o.ReceivedAmounts[0].Online())
	assert.False(t, o.ReceivedAmounts[1].Online())
	assert.Equal(t, order.RefundCash, o.Refunds[0].Method)
	assert.Equal(t, "placed", o.StatusHistory[0].Note)
	assert.Equal(t, "proofs/a.png", o.PaymentProofs[0].FileKey)

	byRef, err := tr.GetOrderByRef(tr.ctx, o.Ref)
	require.NoError(t, err)
	assert.Equal(t, o.ID, byRef.ID)
	byToken, err := tr.GetOrderByCheckoutToken(tr.ctx, c.ID, "tok-1")
	require.NoError(t, err)
	assert.Equal(t, o.ID, byToken.ID)
	_, err = tr.GetOrderByCheckoutToken(tr.ctx, tr.client().ID, "tok-1")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound, "tokens are per client")
}

func TestOrderUpdateKeepsItemIDs(t *testing.T) {
	tr := newTestRepo(t)
	c := tr.client()
	o := tr.order(c.ID)
	itemID := o.Items[0].ID

	upd := *o
	upd.Status = order.StatusInProgress
	upd.Items = append([]order.Item{}, o.Items...)
	upd.Items[0].Progress = order.ItemProgressCrafting
	upd.Items = append(upd.Items, order.Item{Quantity: 1, Snapshot: order.ItemSnapshot{ProductName: "New", Price: 5}})
	upd.StatusHistory = append(upd.StatusHistory, order.StatusChange{Status: order.StatusInProgress, At: time.Now()})

	got, err := tr.UpdateOrderByID(tr.ctx, o.ID, &upd)
	require.NoError(t, err)
	assert.Equal(t, order.StatusInProgress, got.Status)
	assert.Equal(t, o.CreatedAt, got.CreatedAt)
	require.Len(t, got.Items, 2)
	assert.Equal(t, itemID, got.Items[0].ID)
	assert.Equal(t, order.ItemProgressCrafting, got.Items[0].Progress)
	assert.True(t, ids.Valid(got.Items[1].ID))
	assert.Len(t, got.StatusHistory, 1)

	upd.Items = upd.Items[1:]
	got, err = tr.UpdateOrderByID(tr.ctx, o.ID, &upd)
	require.NoError(t, err)
	require.Len(t, got.Items, 1)
	assert.Equal(t, 1, tr.count("order_items"))

	_, err = tr.UpdateOrderByID(tr.ctx, ids.New(), &upd)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
}

func TestOrderQueries(t *testing.T) {
	tr := newTestRepo(t)
	c1, c2 := tr.client(), tr.client()
	craftsman := tr.user(func(u *user.User) { u.Craftsman = &user.Craftsman{HourlyRate: 50} })
	prod := tr.product()

	staff := tr.order(c1.ID, func(o *order.Order) { o.Source = order.SourceStaff })
	legacy := tr.order(c1.ID) // no source: a staff order
	online := tr.order(c2.ID, func(o *order.Order) {
		o.Source = order.SourceStorefront
		o.Deposit = order.Deposit{Amount: 10, Status: order.DepositProofSubmitted}
		o.Items[0].CraftsmanID = craftsman.ID
		o.Items[0].Snapshot.ProductID = prod.ID
		o.Items[0].Snapshot.VariantID = prod.Variants[0].ID
	})

	ids := func(os []order.Order) []string {
		out := make([]string, len(os))
		for i := range os {
			out[i] = os[i].ID
		}
		return out
	}

	all, err := tr.GetOrders(tr.ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{online.ID, legacy.ID, staff.ID}, ids(all), "newest first")
	assert.Nil(t, all[0].Client)

	got, err := tr.GetOrders(tr.ctx, order.WithSource(order.SourceStaff))
	require.NoError(t, err)
	assert.Equal(t, []string{legacy.ID, staff.ID}, ids(got), "staff matches orders without a source")
	got, err = tr.GetOrders(tr.ctx, order.WithSource(order.SourceStorefront), order.WithDepositStatus(order.DepositProofSubmitted))
	require.NoError(t, err)
	assert.Equal(t, []string{online.ID}, ids(got))
	got, err = tr.GetOrders(tr.ctx, order.WithDepositStatus(order.DepositConfirmed))
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = tr.GetOrdersByClientID(tr.ctx, c1.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{legacy.ID, staff.ID}, ids(got))
	got, err = tr.GetOrdersByCraftsmanID(tr.ctx, craftsman.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{online.ID}, ids(got))

	// Population (craftsmen and item products never worked on Mongo).
	full, err := tr.GetOrderByID(tr.ctx, online.ID,
		order.WithPopulatedClient, order.WithPopulatedCraftsman, order.WithPopulatedItemProducts)
	require.NoError(t, err)
	require.NotNil(t, full.Client)
	assert.Equal(t, c2.Name, full.Client.Name)
	require.NotNil(t, full.Items[0].Craftsman)
	assert.Equal(t, craftsman.Username, full.Items[0].Craftsman.Username)
	require.NotNil(t, full.Items[0].Product)
	assert.Equal(t, prod.Name, full.Items[0].Product.Name)

	populated, err := tr.GetOrders(tr.ctx, order.WithPopulatedClient, order.WithPopulatedCraftsman)
	require.NoError(t, err)
	for _, o := range populated {
		require.NotNil(t, o.Client)
		assert.Equal(t, o.ClientID, o.Client.ID)
	}
	assert.Nil(t, populated[1].Items[0].Craftsman, "unassigned items stay empty")
}

func TestOrderErrors(t *testing.T) {
	tr := newTestRepo(t)
	c := tr.client()
	o := tr.order(c.ID, func(o *order.Order) { o.CheckoutToken = "tok" })

	_, err := tr.CreateOrder(tr.ctx, &order.Order{Ref: "R2", ClientID: c.ID, Status: order.StatusConfirmed, CheckoutToken: "tok"})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "a checkout token places one order")
	_, err = tr.CreateOrder(tr.ctx, &order.Order{Ref: o.Ref, ClientID: c.ID, Status: order.StatusConfirmed})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "refs are unique")
	_, err = tr.CreateOrder(tr.ctx, &order.Order{Ref: "R3", ClientID: ids.New(), Status: order.StatusConfirmed})
	assert.ErrorIs(t, err, errs.ErrInvalidID, "unknown client")
	_, err = tr.CreateOrder(tr.ctx, &order.Order{Ref: "R4", ClientID: "507f1f77bcf86cd799439011", Status: order.StatusConfirmed})
	assert.ErrorIs(t, err, errs.ErrInvalidID)
	assert.Equal(t, 1, tr.count("orders"))

	// An online payment is recorded once per order.
	pid := ids.New()
	upd := *o
	upd.ReceivedAmounts = []order.ReceivedAmount{{Amount: 1, Date: time.Now(), PaymentID: pid}, {Amount: 1, Date: time.Now(), PaymentID: pid}}
	_, err = tr.UpdateOrderByID(tr.ctx, o.ID, &upd)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)
	got, err := tr.GetOrderByID(tr.ctx, o.ID)
	require.NoError(t, err)
	assert.Empty(t, got.ReceivedAmounts, "the failed save is rolled back")
	assert.Len(t, got.Items, 1)

	_, err = tr.GetOrderByID(tr.ctx, "bad")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
	_, err = tr.GetOrderByRef(tr.ctx, "nope")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.GetOrdersByCraftsmanID(tr.ctx, "bad")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
}
