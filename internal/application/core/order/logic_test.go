package order_test

import (
	"context"
	"testing"

	"github.com/go-playground/validator/v10/non-standard/validators"
	"time"

	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	cart_mock "github.com/omareloui/odinls/internal/application/core/cart/mocks"
	client_mock "github.com/omareloui/odinls/internal/application/core/client/mocks"
	counter_mock "github.com/omareloui/odinls/internal/application/core/counter/mocks"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/order"
	order_mock "github.com/omareloui/odinls/internal/application/core/order/mocks"
	"github.com/omareloui/odinls/internal/application/core/product"
	product_mock "github.com/omareloui/odinls/internal/application/core/product/mocks"
	shipping_mock "github.com/omareloui/odinls/internal/application/core/shipping/mocks"
	"github.com/omareloui/odinls/internal/application/core/user"
	user_mock "github.com/omareloui/odinls/internal/application/core/user/mocks"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces/txtest"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	orderID   = "01J00000000000000000000006"
	clientID  = "01J00000000000000000000014"
	prodID    = "01J00000000000000000000002"
	variantA  = "01J00000000000000000000018"
	variantB  = "01J00000000000000000000019"
	itemID    = "01J00000000000000000000020"
	unknownID = "01J00000000000000000000001"
)

var (
	adminClaims     = &jwtadapter.AccessClaims{ID: "a", Role: user.Admin}
	craftsmanClaims = &jwtadapter.AccessClaims{ID: "c", Role: user.NoAuthority, Craftsman: &user.Craftsman{HourlyRate: 100}}
	moderatorClaims = &jwtadapter.AccessClaims{ID: "m", Role: user.Moderator}
	customerClaims  = &jwtadapter.AccessClaims{ID: "u", Role: user.NoAuthority}
)

type deps struct {
	tx       *txtest.Tx
	repo     *order_mock.MockOrderRepository
	prods    *product_mock.MockProductService
	counter  *counter_mock.MockCounterService
	carts    *cart_mock.MockCartService
	clients  *client_mock.MockClientService
	shipping *shipping_mock.MockShippingService
	users    *user_mock.MockUserService
	files    *memFiles
	events   *events.Recorder
	svc      order.OrderService
}

func newDeps(t *testing.T) *deps {
	d := &deps{
		repo:     order_mock.NewMockOrderRepository(t),
		prods:    product_mock.NewMockProductService(t),
		counter:  counter_mock.NewMockCounterService(t),
		carts:    cart_mock.NewMockCartService(t),
		clients:  client_mock.NewMockClientService(t),
		shipping: shipping_mock.NewMockShippingService(t),
		users:    user_mock.NewMockUserService(t),
		files:    newMemFiles(),
		events:   &events.Recorder{},
		tx:       &txtest.Tx{},
	}
	v := formmap.NewValidator()
	_ = v.RegisterValidation("not_blank", validators.NotBlank)
	d.svc = order.NewOrderService(d.repo, d.tx, d.prods, d.counter, v, conformadaptor.NewSanitizer(), order.StorefrontDeps{
		Carts: d.carts, Clients: d.clients, Shipping: d.shipping, Files: d.files, Users: d.users,
		Events: d.events,
	})
	return d
}

func newProduct() *product.Product {
	return &product.Product{
		ID:       prodID,
		Number:   7,
		Name:     "Minimal Wallet",
		Category: product.Bags,
		Variants: []product.Variant{
			{ID: variantA, Name: "Black", Suffix: "blk", Price: 300, TimeToCraft: 2 * time.Hour},
			{ID: variantB, Name: "Brown", Suffix: "brn", Price: 200, TimeToCraft: time.Hour},
		},
	}
}

func newInput(variantIDs ...string) *order.Order {
	ord := &order.Order{
		ClientID: clientID,
		Status:   order.StatusPendingConfirmation,
	}
	for _, id := range variantIDs {
		ord.Items = append(ord.Items, order.Item{Quantity: 1, Snapshot: order.ItemSnapshot{VariantID: id}})
	}
	return ord
}

// returnArg makes a repo mock return the order it was given.
func returnArg(_ context.Context, ord *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
	return ord, nil
}

func requireFieldErr(t *testing.T, err error, field string) {
	t.Helper()
	var verr *formmap.ValidationError
	require.ErrorAs(t, err, &verr)
	assert.True(t, verr.HasError(field), "expected error on %q, got %v", field, verr.Errors)
}

func TestCreateOrder(t *testing.T) {
	t.Run("forbidden", func(t *testing.T) {
		for name, claims := range map[string]*jwtadapter.AccessClaims{
			"no claims": nil, "customer": customerClaims, "moderator": moderatorClaims,
		} {
			t.Run(name, func(t *testing.T) {
				d := newDeps(t)
				_, err := d.svc.CreateOrder(t.Context(), claims, newInput(variantA))
				assert.ErrorIs(t, err, errs.ErrForbidden)
			})
		}
	})

	for name, claims := range map[string]*jwtadapter.AccessClaims{
		"admin": adminClaims, "craftsman": craftsmanClaims,
	} {
		t.Run("allowed for "+name, func(t *testing.T) {
			d := newDeps(t)
			d.prods.EXPECT().GetProductByVariantID(mock.Anything, claims, variantA).Return(newProduct(), nil)
			d.counter.EXPECT().AddOneToOrder(mock.Anything, claims).Return(uint(55), nil)
			d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).RunAndReturn(returnArg)

			ord, err := d.svc.CreateOrder(t.Context(), claims, newInput(variantA))
			require.NoError(t, err)
			assert.Equal(t, uint(55), ord.Number)
		})
	}

	t.Run("fills snapshot, ref, progress and issuance date", func(t *testing.T) {
		d := newDeps(t)
		d.prods.EXPECT().GetProductByVariantID(mock.Anything, adminClaims, variantA).Return(newProduct(), nil)
		d.prods.EXPECT().GetProductByVariantID(mock.Anything, adminClaims, variantB).Return(newProduct(), nil)
		d.counter.EXPECT().AddOneToOrder(mock.Anything, adminClaims).Return(uint(3), nil)
		d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).RunAndReturn(returnArg)

		input := newInput(variantA, variantB)
		input.Items[0].ID = itemID // client supplied ids are ignored on create
		input.Items[0].Snapshot.Price = 1

		before := time.Now()
		ord, err := d.svc.CreateOrder(t.Context(), adminClaims, input)
		require.NoError(t, err)

		assert.Len(t, ord.Ref, 8)
		assert.False(t, ord.Timeline.IssuanceDate.Before(before))

		p := newProduct()
		v := p.Variants[0]
		v.ProductSKU = p.SKU()

		first := ord.Items[0]
		assert.Empty(t, first.ID)
		assert.Equal(t, order.ItemProgressNotStarted, first.Progress)
		assert.Equal(t, order.ItemSnapshot{
			ProductID:   prodID,
			ProductName: "Minimal Wallet",
			Category:    product.Bags,
			VariantID:   variantA,
			VariantName: "Black",
			SKU:         v.SKU(),
			Price:       300,
			TimeToCraft: 2 * time.Hour,
		}, first.Snapshot)
		assert.Equal(t, variantB, ord.Items[1].Snapshot.VariantID)
		assert.Equal(t, float64(200), ord.Items[1].Snapshot.Price)
		assert.Equal(t, float64(500), ord.Subtotal())
	})

	t.Run("unknown variant is a validation error on the item", func(t *testing.T) {
		d := newDeps(t)
		d.prods.EXPECT().GetProductByVariantID(mock.Anything, adminClaims, unknownID).Return(nil, errs.ErrDocumentNotFound)

		_, err := d.svc.CreateOrder(t.Context(), adminClaims, newInput(unknownID))
		requireFieldErr(t, err, "Items[0].Snapshot.VariantID")
	})

	t.Run("missing variant is a validation error on the item", func(t *testing.T) {
		d := newDeps(t)
		_, err := d.svc.CreateOrder(t.Context(), adminClaims, newInput(""))
		requireFieldErr(t, err, "Items[0].Snapshot.VariantID")
	})

	t.Run("product service failures propagate", func(t *testing.T) {
		d := newDeps(t)
		d.prods.EXPECT().GetProductByVariantID(mock.Anything, adminClaims, variantA).Return(nil, errs.ErrForbidden)
		_, err := d.svc.CreateOrder(t.Context(), adminClaims, newInput(variantA))
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("validation", func(t *testing.T) {
		t.Run("no items", func(t *testing.T) {
			d := newDeps(t)
			_, err := d.svc.CreateOrder(t.Context(), adminClaims, newInput())
			requireFieldErr(t, err, "Items")
		})

		t.Run("zero quantity", func(t *testing.T) {
			d := newDeps(t)
			d.prods.EXPECT().GetProductByVariantID(mock.Anything, adminClaims, variantA).Return(newProduct(), nil)
			input := newInput(variantA)
			input.Items[0].Quantity = 0
			_, err := d.svc.CreateOrder(t.Context(), adminClaims, input)
			requireFieldErr(t, err, "Items[0].Quantity")
		})

		t.Run("invalid price addon", func(t *testing.T) {
			d := newDeps(t)
			d.prods.EXPECT().GetProductByVariantID(mock.Anything, adminClaims, variantA).Return(newProduct(), nil)
			input := newInput(variantA)
			input.PriceAddons = []order.PriceAddon{{Kind: order.PriceAddonKindFees, Amount: -1}}
			_, err := d.svc.CreateOrder(t.Context(), adminClaims, input)
			requireFieldErr(t, err, "PriceAddons[0].Amount")
		})

		t.Run("past issuance date is allowed", func(t *testing.T) {
			d := newDeps(t)
			d.prods.EXPECT().GetProductByVariantID(mock.Anything, adminClaims, variantA).Return(newProduct(), nil)
			d.counter.EXPECT().AddOneToOrder(mock.Anything, adminClaims).Return(uint(1), nil)
			d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).RunAndReturn(returnArg)
			input := newInput(variantA)
			input.Timeline.IssuanceDate = time.Now().AddDate(0, 0, -3).Truncate(24 * time.Hour)
			_, err := d.svc.CreateOrder(t.Context(), adminClaims, input)
			assert.NoError(t, err)
		})
	})
}

func storedOrder() *order.Order {
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return &order.Order{
		ID:           orderID,
		Ref:          "ABCD1234",
		Number:       42,
		ClientID:     clientID,
		CustomerName: "Walk-in",
		Status:       order.StatusConfirmed,
		Timeline:     order.Timeline{IssuanceDate: created},
		CreatedAt:    created,
		Items: []order.Item{{
			ID:          itemID,
			Progress:    order.ItemProgressCrafting,
			CraftsmanID: "01J00000000000000000000025",
			Quantity:    1,
			Snapshot: order.ItemSnapshot{
				ProductID: prodID, ProductName: "Minimal Wallet", Category: product.Bags,
				VariantID: variantA, VariantName: "Black", SKU: "BAG007-blk", Price: 250,
			},
		}},
	}
}

func TestUpdateOrderByID(t *testing.T) {
	t.Run("forbidden", func(t *testing.T) {
		for name, claims := range map[string]*jwtadapter.AccessClaims{
			"no claims": nil, "customer": customerClaims, "moderator": moderatorClaims,
		} {
			t.Run(name, func(t *testing.T) {
				d := newDeps(t)
				_, err := d.svc.UpdateOrderByID(t.Context(), claims, orderID, newInput(variantA))
				assert.ErrorIs(t, err, errs.ErrForbidden)
			})
		}
	})

	t.Run("missing order", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(nil, errs.ErrDocumentNotFound)
		_, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, newInput(variantA))
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	})

	t.Run("keeps stored fields and the snapshot of unchanged items", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storedOrder(), nil)
		var saved *order.Order
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).
			RunAndReturn(func(_ context.Context, _ string, ord *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
				saved = ord
				return ord, nil
			})

		input := newInput(variantA)
		input.Items[0].ID = itemID
		input.Items[0].Quantity = 3
		input.Status = order.StatusInProgress
		// The product price changed since; the order must keep its price.

		_, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, input)
		require.NoError(t, err)

		stored := storedOrder()
		assert.Equal(t, orderID, saved.ID)
		assert.Equal(t, stored.Ref, saved.Ref)
		assert.Equal(t, stored.Number, saved.Number)
		assert.Equal(t, stored.CreatedAt, saved.CreatedAt)
		assert.Equal(t, stored.CustomerName, saved.CustomerName)
		assert.Equal(t, order.StatusInProgress, saved.Status)

		item := saved.Items[0]
		assert.Equal(t, itemID, item.ID)
		assert.Equal(t, uint16(3), item.Quantity)
		assert.Equal(t, order.ItemProgressCrafting, item.Progress)
		assert.Equal(t, stored.Items[0].CraftsmanID, item.CraftsmanID)
		assert.Equal(t, stored.Items[0].Snapshot, item.Snapshot)
	})

	t.Run("refills the snapshot when the variant changes and for new items", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storedOrder(), nil)
		d.prods.EXPECT().GetProductByVariantID(mock.Anything, craftsmanClaims, variantB).Return(newProduct(), nil).Times(2)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).
			RunAndReturn(func(_ context.Context, _ string, ord *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
				return ord, nil
			})

		input := newInput(variantB, variantB)
		input.Items[0].ID = itemID

		ord, err := d.svc.UpdateOrderByID(t.Context(), craftsmanClaims, orderID, input)
		require.NoError(t, err)

		changed := ord.Items[0]
		assert.Equal(t, itemID, changed.ID)
		assert.Equal(t, order.ItemProgressCrafting, changed.Progress)
		assert.Equal(t, "Brown", changed.Snapshot.VariantName)
		assert.Equal(t, float64(200), changed.Snapshot.Price)

		added := ord.Items[1]
		assert.Empty(t, added.ID)
		assert.Equal(t, order.ItemProgressNotStarted, added.Progress)
		assert.Equal(t, variantB, added.Snapshot.VariantID)
	})

	t.Run("unknown item ids are treated as new items", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storedOrder(), nil)
		d.prods.EXPECT().GetProductByVariantID(mock.Anything, adminClaims, variantA).Return(newProduct(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).
			RunAndReturn(func(_ context.Context, _ string, ord *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
				return ord, nil
			})

		input := newInput(variantA)
		input.Items[0].ID = unknownID

		ord, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, input)
		require.NoError(t, err)
		assert.Empty(t, ord.Items[0].ID)
		assert.Equal(t, float64(300), ord.Items[0].Snapshot.Price)
	})
}

func TestReads(t *testing.T) {
	for name, claims := range map[string]*jwtadapter.AccessClaims{
		"no claims": nil, "customer": customerClaims,
	} {
		t.Run("forbidden for "+name, func(t *testing.T) {
			d := newDeps(t)
			_, err := d.svc.GetOrders(t.Context(), claims)
			assert.ErrorIs(t, err, errs.ErrForbidden)
			_, err = d.svc.GetOrderByID(t.Context(), claims, orderID)
			assert.ErrorIs(t, err, errs.ErrForbidden)
		})
	}

	t.Run("allowed for moderators", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrders(mock.Anything).Return([]order.Order{}, nil)
		_, err := d.svc.GetOrders(t.Context(), moderatorClaims)
		assert.NoError(t, err)
	})
}

func TestTotalPrice(t *testing.T) {
	item := func(price float64, qty uint16) order.Item {
		return order.Item{Quantity: qty, Snapshot: order.ItemSnapshot{Price: price}}
	}

	t.Run("subtotal sums items, custom price wins", func(t *testing.T) {
		ord := order.Order{Items: []order.Item{item(300, 2), item(200, 1)}}
		ord.Items[1].CustomUnitPrice = 150
		assert.Equal(t, float64(750), ord.Subtotal())
		assert.Equal(t, float64(750), ord.TotalPrice())
	})

	t.Run("absolute addons", func(t *testing.T) {
		ord := order.Order{
			Items: []order.Item{item(300, 2), item(200, 1)},
			PriceAddons: []order.PriceAddon{
				{Kind: order.PriceAddonKindFees, Amount: 50},
				{Kind: order.PriceAddonKindTaxes, Amount: 100},
				{Kind: order.PriceAddonKindShipping, Amount: 60},
				{Kind: order.PriceAddonKindDiscount, Amount: 100},
			},
		}
		assert.Equal(t, float64(910), ord.TotalPrice())
	})

	t.Run("percentage addons", func(t *testing.T) {
		ord := order.Order{
			Items: []order.Item{item(300, 1)},
			PriceAddons: []order.PriceAddon{
				{Kind: order.PriceAddonKindFees, Amount: 10, IsPercentage: true},
				{Kind: order.PriceAddonKindTaxes, Amount: 20, IsPercentage: true},
				{Kind: order.PriceAddonKindShipping, Amount: 5, IsPercentage: true},
				{Kind: order.PriceAddonKindDiscount, Amount: 30, IsPercentage: true},
			},
		}
		assert.InDelta(t, 306, ord.TotalPrice(), 1e-9)
	})

	t.Run("remaining amount", func(t *testing.T) {
		ord := order.Order{
			Items:           []order.Item{item(300, 1)},
			ReceivedAmounts: []order.ReceivedAmount{{Amount: 100, Date: time.Now()}},
		}
		assert.Equal(t, float64(200), ord.RemainingAmount())
		assert.True(t, ord.NotFullyPaid())
	})
}
