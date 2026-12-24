package order_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/cart"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/order"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	addrID     = "addr1"
	token      = "tok-123"
	otherCliID = "01J00000000000000000000015"
)

// memFiles is an in-memory interfaces.FileStore.
type memFiles struct {
	mu    sync.Mutex
	files map[string][]byte
}

func newMemFiles() *memFiles { return &memFiles{files: map[string][]byte{}} }

func (m *memFiles) Save(_ context.Context, r io.Reader, key string) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[key] = b
	return "", nil
}

func (m *memFiles) Open(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[key]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *memFiles) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, key)
	return nil
}

func newClient() *client.Client {
	return &client.Client{
		ID:     clientID,
		UserID: customerClaims.ID,
		Name:   "Customer",
		Addresses: []client.Address{{
			ID: addrID, Governorate: shipping.Cairo, City: "Nasr City",
			Street: "12 Abbas St", Phone: "01001234567", IsDefault: true,
		}},
	}
}

func newCart() *cart.Cart {
	return &cart.Cart{UserID: customerClaims.ID, Items: []cart.Item{
		{VariantID: variantA, Quantity: 2},
		{VariantID: variantB, Quantity: 1},
	}}
}

// newLines are the resolved lines of newCart: variant A (300 × 2, 50%
// deposit, made to order) and variant B (200 × 1, no deposit, in stock).
func newLines() []product.CheckoutLine {
	return []product.CheckoutLine{
		{
			VariantID: variantA, Quantity: 2, ProductID: prodID, ProductName: "Minimal Wallet",
			Category: product.Bags, VariantName: "Black", SKU: "BAGS007-blk",
			UnitPrice: 300, DepositPercent: 50, StockMode: product.MadeToOrder,
		},
		{
			VariantID: variantB, Quantity: 1, ProductID: prodID, ProductName: "Minimal Wallet",
			Category: product.Bags, VariantName: "Brown", SKU: "BAGS007-brn",
			UnitPrice: 200, StockMode: product.InStock, MaxQty: 3,
		},
	}
}

func deliveryInput() *order.CheckoutInput {
	return &order.CheckoutInput{Token: token, ShippingMethod: shipping.Delivery, AddressID: addrID}
}

// expectCheckout sets up a customer with newCart, newLines and a 50 EGP
// delivery to Cairo.
func expectCheckout(d *deps) {
	d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
	d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, token).Return(nil, errs.ErrDocumentNotFound).Once()
	d.carts.EXPECT().GetMyCart(mock.Anything, customerClaims).Return(newCart(), nil)
	d.prods.EXPECT().ResolveLines(mock.Anything, customerClaims, mock.Anything).Return(newLines(), nil)
	d.shipping.EXPECT().Quote(mock.Anything, shipping.Delivery, shipping.Cairo).
		Return(&shipping.Quote{Method: shipping.Delivery, Governorate: shipping.Cairo, Fee: 50, EstimatedDays: 3}, nil).Maybe()
}

func TestDepositForLines(t *testing.T) {
	t.Run("per-item weighted, rounded up", func(t *testing.T) {
		lines := []product.CheckoutLine{
			{UnitPrice: 333, Quantity: 1, DepositPercent: 50}, // 166.5
			{UnitPrice: 100, Quantity: 2, DepositPercent: 0},
		}
		dep := order.DepositForLines(lines)
		assert.Equal(t, 167.0, dep.Amount)
		assert.Equal(t, order.DepositAwaiting, dep.Status)
		assert.InDelta(t, 31.33, dep.Percent, 0.01)
	})

	t.Run("none", func(t *testing.T) {
		dep := order.DepositForLines([]product.CheckoutLine{{UnitPrice: 100, Quantity: 1}})
		assert.Zero(t, dep.Amount)
		assert.Equal(t, order.DepositNone, dep.Status)
		assert.False(t, dep.Required())
	})

	t.Run("float noise doesn't round up a pound", func(t *testing.T) {
		dep := order.DepositForPercent(300, 33.333333333333336)
		assert.Equal(t, 100.0, dep.Amount)
	})
}

func TestPlaceStorefrontOrder(t *testing.T) {
	t.Run("needs claims and a token", func(t *testing.T) {
		d := newDeps(t)
		_, err := d.svc.PlaceStorefrontOrder(t.Context(), nil, deliveryInput())
		assert.ErrorIs(t, err, errs.ErrForbidden)

		_, err = d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, &order.CheckoutInput{ShippingMethod: shipping.Pickup})
		assert.ErrorIs(t, err, order.ErrInvalidCheckout)
	})

	t.Run("delivery to a saved address", func(t *testing.T) {
		d := newDeps(t)
		expectCheckout(d)
		d.prods.EXPECT().ReserveStock(mock.Anything, newLines()).Return(nil).Once()
		d.counter.EXPECT().NextOrderNumber(mock.Anything).Return(uint(9), nil)
		d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).RunAndReturn(returnArg)
		d.carts.EXPECT().Clear(mock.Anything, customerClaims).Return(nil).Once()

		ord, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		require.NoError(t, err)

		assert.Equal(t, uint(9), ord.Number)
		assert.Len(t, ord.Ref, 8)
		assert.Equal(t, clientID, ord.ClientID)
		assert.Equal(t, order.SourceStorefront, ord.Source)
		assert.Equal(t, order.StatusPendingConfirmation, ord.Status)
		assert.Equal(t, order.PaymentCOD, ord.PaymentMethod)
		assert.Equal(t, token, ord.CheckoutToken)
		require.Len(t, ord.Items, 2)
		assert.Equal(t, 300.0, ord.Items[0].Snapshot.Price)
		assert.Equal(t, uint16(2), ord.Items[0].Quantity)

		require.NotNil(t, ord.ShippingAddress)
		assert.Equal(t, shipping.Cairo, ord.ShippingAddress.Governorate)
		assert.Equal(t, 3, ord.ShippingDays)
		assert.Equal(t, 50.0, ord.ShippingFee())

		assert.Equal(t, 800.0, ord.Subtotal())
		assert.Equal(t, 850.0, ord.TotalPrice())
		assert.Equal(t, 300.0, ord.Deposit.Amount) // 50% of the 600 line
		assert.Equal(t, order.DepositAwaiting, ord.Deposit.Status)
		assert.Equal(t, 550.0, ord.BalanceDue())

		assert.Equal(t, []string{"order.placed"}, eventNames(d.events.Events()))
	})

	t.Run("pickup is free and has no address", func(t *testing.T) {
		d := newDeps(t)
		expectCheckout(d)
		d.shipping.EXPECT().Quote(mock.Anything, shipping.Pickup, shipping.Governorate("")).Return(&shipping.Quote{Method: shipping.Pickup}, nil)
		d.prods.EXPECT().ReserveStock(mock.Anything, mock.Anything).Return(nil)
		d.counter.EXPECT().NextOrderNumber(mock.Anything).Return(uint(1), nil)
		d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).RunAndReturn(returnArg)
		d.carts.EXPECT().Clear(mock.Anything, customerClaims).Return(nil)

		ord, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, &order.CheckoutInput{Token: token, ShippingMethod: shipping.Pickup})
		require.NoError(t, err)
		assert.Nil(t, ord.ShippingAddress)
		assert.Zero(t, ord.ShippingFee())
		assert.Empty(t, ord.PriceAddons)
	})

	t.Run("repeated submit returns the placed order", func(t *testing.T) {
		d := newDeps(t)
		placed := &order.Order{ID: orderID, Ref: "ABCD1234"}
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, token).Return(placed, nil)

		ord, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		require.NoError(t, err)
		assert.Same(t, placed, ord)
		assert.Empty(t, d.events.Events(), "placed once, announced once")
	})

	t.Run("empty cart", func(t *testing.T) {
		d := newDeps(t)
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, token).Return(nil, errs.ErrDocumentNotFound)
		d.carts.EXPECT().GetMyCart(mock.Anything, customerClaims).Return(&cart.Cart{}, nil)

		_, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		assert.ErrorIs(t, err, order.ErrCartEmpty)
	})

	t.Run("lines with issues", func(t *testing.T) {
		d := newDeps(t)
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, token).Return(nil, errs.ErrDocumentNotFound)
		d.carts.EXPECT().GetMyCart(mock.Anything, customerClaims).Return(newCart(), nil)
		lines := newLines()
		lines[1].Issue = product.LineSoldOut
		d.prods.EXPECT().ResolveLines(mock.Anything, customerClaims, mock.Anything).Return(lines, nil)

		_, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		assert.ErrorIs(t, err, order.ErrCartChanged)
	})

	t.Run("unknown saved address", func(t *testing.T) {
		d := newDeps(t)
		expectCheckout(d)
		in := deliveryInput()
		in.AddressID = "nope"
		_, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, in)
		assert.ErrorIs(t, err, order.ErrAddressRequired)
	})

	t.Run("new address is validated", func(t *testing.T) {
		d := newDeps(t)
		expectCheckout(d)
		in := deliveryInput()
		in.AddressID = ""
		in.NewAddress = client.Address{Governorate: "ATLANTIS", City: "x"}
		_, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, in)
		requireFieldErr(t, err, "NewAddress.Governorate")
		requireFieldErr(t, err, "NewAddress.Street")
		requireFieldErr(t, err, "NewAddress.Phone")
	})

	t.Run("governorate not delivered", func(t *testing.T) {
		d := newDeps(t)
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, token).Return(nil, errs.ErrDocumentNotFound)
		d.carts.EXPECT().GetMyCart(mock.Anything, customerClaims).Return(newCart(), nil)
		d.prods.EXPECT().ResolveLines(mock.Anything, customerClaims, mock.Anything).Return(newLines(), nil)
		d.shipping.EXPECT().Quote(mock.Anything, shipping.Delivery, shipping.Cairo).Return(nil, shipping.ErrNotDeliverable)

		_, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		assert.ErrorIs(t, err, shipping.ErrNotDeliverable)
	})

	t.Run("sold out while placing", func(t *testing.T) {
		d := newDeps(t)
		expectCheckout(d)
		d.prods.EXPECT().ReserveStock(mock.Anything, mock.Anything).Return(product.ErrOutOfStock)

		_, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		assert.ErrorIs(t, err, order.ErrCartChanged)
	})

	t.Run("failed insert fails the whole transaction", func(t *testing.T) {
		d := newDeps(t)
		expectCheckout(d)
		d.prods.EXPECT().ReserveStock(mock.Anything, mock.Anything).Return(nil)
		d.counter.EXPECT().NextOrderNumber(mock.Anything).Return(uint(1), nil)
		boom := errors.New("boom")
		d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).Return(nil, boom)

		// No compensation: the reservation, counter and cart roll back
		// with the transaction (no ReleaseStock or Clear is expected).
		_, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		assert.ErrorIs(t, err, boom)
		assert.Equal(t, 1, d.tx.Calls())
		assert.Empty(t, d.events.Events(), "nothing is announced")
	})

	t.Run("failed cart clear fails the whole transaction", func(t *testing.T) {
		d := newDeps(t)
		expectCheckout(d)
		d.prods.EXPECT().ReserveStock(mock.Anything, mock.Anything).Return(nil)
		d.counter.EXPECT().NextOrderNumber(mock.Anything).Return(uint(1), nil)
		d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).Return(storefrontOrder(), nil)
		boom := errors.New("boom")
		d.carts.EXPECT().Clear(mock.Anything, customerClaims).Return(boom)

		_, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		assert.ErrorIs(t, err, boom)
		assert.Empty(t, d.events.Events(), "nothing is announced")
	})

	t.Run("losing a double-submit race returns the winner's order", func(t *testing.T) {
		d := newDeps(t)
		expectCheckout(d)
		d.prods.EXPECT().ReserveStock(mock.Anything, mock.Anything).Return(nil)
		d.counter.EXPECT().NextOrderNumber(mock.Anything).Return(uint(1), nil)
		d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).Return(nil, errs.ErrDocumentAlreadyExists)
		winner := &order.Order{ID: orderID}
		d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, token).Return(winner, nil).Once()

		ord, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
		require.NoError(t, err)
		assert.Same(t, winner, ord)
	})
}

func storefrontOrder() *order.Order {
	return &order.Order{
		ID: orderID, Ref: "ABCD1234", ClientID: clientID,
		Status: order.StatusPendingConfirmation, Source: order.SourceStorefront,
		Items: []order.Item{{ID: itemID, Quantity: 2, Snapshot: order.ItemSnapshot{
			ProductID: prodID, ProductName: "Minimal Wallet", Category: product.Bags,
			VariantID: variantA, VariantName: "Black", Price: 300,
		}}},
		Timeline: order.Timeline{IssuanceDate: time.Now()},
		Deposit:  order.Deposit{Percent: 50, Amount: 300, Status: order.DepositAwaiting},
	}
}

func TestGetMyOrderByRef(t *testing.T) {
	t.Run("own order", func(t *testing.T) {
		d := newDeps(t)
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		d.repo.EXPECT().GetOrderByRef(mock.Anything, "ABCD1234").Return(storefrontOrder(), nil)

		ord, err := d.svc.GetMyOrderByRef(t.Context(), customerClaims, "abcd-1234")
		require.NoError(t, err)
		assert.Equal(t, orderID, ord.ID)
	})

	t.Run("someone else's order is not found", func(t *testing.T) {
		d := newDeps(t)
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		other := storefrontOrder()
		other.ClientID = otherCliID
		d.repo.EXPECT().GetOrderByRef(mock.Anything, "ABCD1234").Return(other, nil)

		_, err := d.svc.GetMyOrderByRef(t.Context(), customerClaims, "ABCD1234")
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	})
}

var pngHeader = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

func TestAddPaymentProof(t *testing.T) {
	expectOwnOrder := func(d *deps, ord *order.Order) {
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		d.repo.EXPECT().GetOrderByRef(mock.Anything, "ABCD1234").Return(ord, nil)
	}

	t.Run("stores the file and marks the proof submitted", func(t *testing.T) {
		d := newDeps(t)
		expectOwnOrder(d, storefrontOrder())
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storefrontOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(
			func(_ context.Context, _ string, ord *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
				return ord, nil
			})

		ord, err := d.svc.AddPaymentProof(t.Context(), customerClaims, "ABCD1234", bytes.NewReader(pngHeader), " paid via InstaPay ")
		require.NoError(t, err)
		require.Len(t, ord.PaymentProofs, 1)
		p := ord.PaymentProofs[0]
		assert.Equal(t, "image/png", p.ContentType)
		assert.Equal(t, "paid via InstaPay", p.Note)
		assert.True(t, strings.HasPrefix(p.FileKey, "proofs/"+orderID+"/"))
		assert.Equal(t, order.DepositProofSubmitted, ord.Deposit.Status)
		assert.Contains(t, d.files.files, p.FileKey)
		assert.Equal(t, 1, d.tx.Calls())
	})

	t.Run("deposit closed while the file was saved: the file goes", func(t *testing.T) {
		d := newDeps(t)
		expectOwnOrder(d, storefrontOrder())
		confirmed := storefrontOrder()
		confirmed.Deposit.Status = order.DepositConfirmed
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(confirmed, nil)

		_, err := d.svc.AddPaymentProof(t.Context(), customerClaims, "ABCD1234", bytes.NewReader(pngHeader), "")
		assert.ErrorIs(t, err, order.ErrDepositClosed)
		assert.Empty(t, d.files.files, "the orphan file is removed")
	})

	t.Run("failed save removes the file", func(t *testing.T) {
		d := newDeps(t)
		expectOwnOrder(d, storefrontOrder())
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storefrontOrder(), nil)
		boom := errors.New("boom")
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).Return(nil, boom)

		_, err := d.svc.AddPaymentProof(t.Context(), customerClaims, "ABCD1234", bytes.NewReader(pngHeader), "")
		assert.ErrorIs(t, err, boom)
		assert.Empty(t, d.files.files)
		assert.Empty(t, d.events.Events())
	})

	t.Run("rejects other file types", func(t *testing.T) {
		d := newDeps(t)
		expectOwnOrder(d, storefrontOrder())
		_, err := d.svc.AddPaymentProof(t.Context(), customerClaims, "ABCD1234", strings.NewReader("<html>hi</html>"), "")
		assert.ErrorIs(t, err, order.ErrInvalidProof)
		assert.Empty(t, d.files.files)
	})

	t.Run("not once the deposit is confirmed", func(t *testing.T) {
		d := newDeps(t)
		ord := storefrontOrder()
		ord.Deposit.Status = order.DepositConfirmed
		expectOwnOrder(d, ord)
		_, err := d.svc.AddPaymentProof(t.Context(), customerClaims, "ABCD1234", bytes.NewReader(pngHeader), "")
		assert.ErrorIs(t, err, order.ErrDepositClosed)
	})
}

func TestDepositActions(t *testing.T) {
	saved := func(_ context.Context, _ string, ord *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
		return ord, nil
	}

	t.Run("staff writers only", func(t *testing.T) {
		d := newDeps(t)
		for _, c := range []*jwtadapter.AccessClaims{nil, customerClaims, moderatorClaims} {
			_, err := d.svc.ConfirmDeposit(t.Context(), c, orderID)
			assert.ErrorIs(t, err, errs.ErrForbidden)
			_, err = d.svc.RejectDepositProof(t.Context(), c, orderID, "")
			assert.ErrorIs(t, err, errs.ErrForbidden)
			_, err = d.svc.SetDepositPercent(t.Context(), c, orderID, 10)
			assert.ErrorIs(t, err, errs.ErrForbidden)
			if c == moderatorClaims {
				continue // staff can view proofs
			}
			_, _, err = d.svc.OpenPaymentProof(t.Context(), c, orderID, "p")
			assert.ErrorIs(t, err, errs.ErrForbidden)
		}
	})

	t.Run("confirm records the payment and confirms the order", func(t *testing.T) {
		d := newDeps(t)
		ord := storefrontOrder()
		ord.Deposit.Status = order.DepositProofSubmitted
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(saved)

		got, err := d.svc.ConfirmDeposit(t.Context(), adminClaims, orderID)
		require.NoError(t, err)
		assert.Equal(t, order.DepositConfirmed, got.Deposit.Status)
		assert.Equal(t, order.StatusConfirmed, got.Status)
		require.Len(t, got.ReceivedAmounts, 1)
		assert.Equal(t, 300.0, got.ReceivedAmounts[0].Amount)
		assert.Equal(t, 300.0, got.RemainingAmount())
	})

	t.Run("can't confirm twice", func(t *testing.T) {
		d := newDeps(t)
		ord := storefrontOrder()
		ord.Deposit.Status = order.DepositConfirmed
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		_, err := d.svc.ConfirmDeposit(t.Context(), adminClaims, orderID)
		assert.ErrorIs(t, err, order.ErrDepositClosed)
	})

	t.Run("reject sends it back to awaiting with a note", func(t *testing.T) {
		d := newDeps(t)
		ord := storefrontOrder()
		ord.Deposit.Status = order.DepositProofSubmitted
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(ord, nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(saved)

		got, err := d.svc.RejectDepositProof(t.Context(), craftsmanClaims, orderID, " amount doesn't match ")
		require.NoError(t, err)
		assert.Equal(t, order.DepositAwaiting, got.Deposit.Status)
		assert.Equal(t, "amount doesn't match", got.Deposit.RejectionNote)
	})

	t.Run("override percent", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storefrontOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(saved)

		got, err := d.svc.SetDepositPercent(t.Context(), adminClaims, orderID, 25)
		require.NoError(t, err)
		assert.Equal(t, 150.0, got.Deposit.Amount)
		assert.Equal(t, 25.0, got.Deposit.Percent)
		assert.Equal(t, order.DepositAwaiting, got.Deposit.Status)
	})

	t.Run("override to zero drops the deposit", func(t *testing.T) {
		d := newDeps(t)
		d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(storefrontOrder(), nil)
		d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything, mock.Anything).RunAndReturn(saved)

		got, err := d.svc.SetDepositPercent(t.Context(), adminClaims, orderID, 0)
		require.NoError(t, err)
		assert.False(t, got.Deposit.Required())
		assert.Equal(t, order.DepositNone, got.Deposit.Status)
	})
}

func TestStaffEditKeepsCheckoutDetails(t *testing.T) {
	d := newDeps(t)
	curr := storefrontOrder()
	curr.ShippingMethod = shipping.Delivery
	curr.ShippingAddress = &newClient().Addresses[0]
	curr.CheckoutToken = token
	curr.PaymentProofs = []order.Proof{{ID: "p1"}}
	d.repo.EXPECT().GetOrderByID(mock.Anything, orderID).Return(curr, nil)
	d.repo.EXPECT().UpdateOrderByID(mock.Anything, orderID, mock.Anything).RunAndReturn(
		func(_ context.Context, _ string, ord *order.Order, _ ...order.RetrieveOptsFunc) (*order.Order, error) {
			return ord, nil
		})

	in := newInput()
	in.Items = []order.Item{{ID: itemID, Quantity: 3, Snapshot: order.ItemSnapshot{VariantID: variantA}}}
	got, err := d.svc.UpdateOrderByID(t.Context(), adminClaims, orderID, in)
	require.NoError(t, err)
	assert.Equal(t, order.SourceStorefront, got.Source)
	assert.Equal(t, curr.Deposit, got.Deposit)
	assert.Equal(t, token, got.CheckoutToken)
	assert.NotNil(t, got.ShippingAddress)
	assert.Len(t, got.PaymentProofs, 1)
}

func TestPlaceStorefrontOrderKeepsPersonalization(t *testing.T) {
	d := newDeps(t)
	d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
	d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, token).Return(nil, errs.ErrDocumentNotFound).Once()
	d.carts.EXPECT().GetMyCart(mock.Anything, customerClaims).Return(&cart.Cart{UserID: customerClaims.ID, Items: []cart.Item{
		{VariantID: variantA, Quantity: 1, Personalization: map[string]string{"initials": "OE"}},
	}}, nil)
	vals := []product.PersonalizationValue{{Key: "initials", Label: "Initials", Value: "OE", Surcharge: 50}}
	d.prods.EXPECT().ResolveLines(mock.Anything, customerClaims, mock.Anything).Return([]product.CheckoutLine{{
		VariantID: variantA, Quantity: 1, ProductID: prodID, ProductName: "Minimal Wallet",
		Category: product.Bags, VariantName: "Black", SKU: "BAGS007-blk",
		UnitPrice: 350, Surcharge: 50, Personalization: vals,
		DepositPercent: 50, StockMode: product.MadeToOrder,
	}}, nil)
	d.shipping.EXPECT().Quote(mock.Anything, shipping.Delivery, shipping.Cairo).Return(&shipping.Quote{Method: shipping.Delivery, Fee: 50}, nil)
	d.prods.EXPECT().ReserveStock(mock.Anything, mock.Anything).Return(nil)
	d.counter.EXPECT().NextOrderNumber(mock.Anything).Return(uint(9), nil)
	d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).RunAndReturn(returnArg)
	d.carts.EXPECT().Clear(mock.Anything, customerClaims).Return(nil)

	ord, err := d.svc.PlaceStorefrontOrder(t.Context(), customerClaims, deliveryInput())
	require.NoError(t, err)
	snap := ord.Items[0].Snapshot
	assert.True(t, snap.Personalized())
	assert.Equal(t, vals, snap.Personalization)
	assert.Equal(t, 350.0, snap.Price)
	assert.Equal(t, 50.0, snap.Surcharge)
	assert.Equal(t, 175.0, ord.Deposit.Amount)
}

func TestPlaceCustomOrder(t *testing.T) {
	input := func() *order.CustomOrderInput {
		return &order.CustomOrderInput{
			RequestRef: "REQ00001", Name: "Custom Wallets", Category: product.Wallets,
			Price: 1200, DepositPercent: 50, LeadTimeDays: 10,
			Checkout: order.CheckoutInput{Token: "custom-request:r1", ShippingMethod: shipping.Delivery, AddressID: addrID},
		}
	}

	t.Run("one custom item, quoted deposit", func(t *testing.T) {
		d := newDeps(t)
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, "custom-request:r1").Return(nil, errs.ErrDocumentNotFound)
		d.shipping.EXPECT().Quote(mock.Anything, shipping.Delivery, shipping.Cairo).Return(&shipping.Quote{Method: shipping.Delivery, Fee: 50}, nil)
		d.counter.EXPECT().NextOrderNumber(mock.Anything).Return(uint(12), nil)
		d.repo.EXPECT().CreateOrder(mock.Anything, mock.Anything).RunAndReturn(returnArg)

		ord, err := d.svc.PlaceCustomOrder(t.Context(), customerClaims, input())
		require.NoError(t, err)
		assert.Equal(t, order.SourceCustomRequest, ord.Source)
		assert.Equal(t, "REQ00001", ord.CustomRequestRef)
		assert.Equal(t, order.StatusPendingConfirmation, ord.Status)
		require.Len(t, ord.Items, 1)
		snap := ord.Items[0].Snapshot
		assert.True(t, snap.Custom)
		assert.Empty(t, snap.VariantID)
		assert.Equal(t, 1200.0, snap.Price)
		assert.Equal(t, 1250.0, ord.TotalPrice())
		assert.Equal(t, 600.0, ord.Deposit.Amount)
		assert.Equal(t, order.DepositAwaiting, ord.Deposit.Status)
		assert.Equal(t, ord.Timeline.IssuanceDate.AddDate(0, 0, 10), ord.Timeline.DueDate)
		assert.Equal(t, []string{"order.placed"}, eventNames(d.events.Events()))
	})

	t.Run("accepting again returns the order", func(t *testing.T) {
		d := newDeps(t)
		existing := &order.Order{ID: "o1"}
		d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(newClient(), nil)
		d.repo.EXPECT().GetOrderByCheckoutToken(mock.Anything, clientID, "custom-request:r1").Return(existing, nil)

		ord, err := d.svc.PlaceCustomOrder(t.Context(), customerClaims, input())
		require.NoError(t, err)
		assert.Same(t, existing, ord)
	})

	t.Run("needs claims, a token and a price", func(t *testing.T) {
		d := newDeps(t)
		_, err := d.svc.PlaceCustomOrder(t.Context(), nil, input())
		assert.ErrorIs(t, err, errs.ErrForbidden)
		in := input()
		in.Price = 0
		_, err = d.svc.PlaceCustomOrder(t.Context(), customerClaims, in)
		assert.ErrorIs(t, err, order.ErrInvalidCheckout)
	})
}
