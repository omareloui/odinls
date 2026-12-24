package cart_test

import (
	"testing"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/cart"
	cart_mock "github.com/omareloui/odinls/internal/application/core/cart/mocks"
	"github.com/omareloui/odinls/internal/application/core/product"
	product_mock "github.com/omareloui/odinls/internal/application/core/product/mocks"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	variantA = "665dbe5ac352610c7e73fa5e"
	variantB = "665dbe5ac352610c7e73fa5f"
)

var customer = &jwtadapter.AccessClaims{ID: "u1", Role: user.NoAuthority}

func newService(t *testing.T) (*cart_mock.MockCartRepository, *product_mock.MockProductService, cart.CartService) {
	repo := cart_mock.NewMockCartRepository(t)
	prods := product_mock.NewMockProductService(t)
	return repo, prods, cart.NewCartService(repo, prods)
}

func saved(c *cart.Cart) (*cart.Cart, error) { return c, nil }

func resolveOK(_ *jwtadapter.AccessClaims, reqs []product.LineRequest) ([]product.CheckoutLine, error) {
	out := []product.CheckoutLine{}
	for _, r := range reqs {
		out = append(out, product.CheckoutLine{VariantID: r.VariantID, Quantity: r.Quantity, UnitPrice: 100})
	}
	return out, nil
}

func TestNeedsClaims(t *testing.T) {
	_, _, svc := newService(t)
	_, err := svc.GetMyCart(nil)
	assert.ErrorIs(t, err, errs.ErrForbidden)
	assert.ErrorIs(t, svc.Clear(nil), errs.ErrForbidden)
}

func TestGetMyCartIsEmptyWhenMissing(t *testing.T) {
	repo, _, svc := newService(t)
	repo.EXPECT().GetCartByUserID("u1").Return(nil, errs.ErrDocumentNotFound)

	c, err := svc.GetMyCart(customer)
	require.NoError(t, err)
	assert.Equal(t, "u1", c.UserID)
	assert.Empty(t, c.Items)
}

func TestAddItem(t *testing.T) {
	t.Run("new line", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID("u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(customer, []product.LineRequest{{VariantID: variantA, Quantity: 2}}).RunAndReturn(resolveOK)
		repo.EXPECT().SaveCart(mock.Anything).RunAndReturn(saved)

		c, err := svc.AddItem(customer, variantA, 2)
		require.NoError(t, err)
		require.Len(t, c.Items, 1)
		assert.Equal(t, 2, c.Count())
	})

	t.Run("adds to an existing line, capped", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID("u1").Return(&cart.Cart{UserID: "u1", Items: []cart.Item{{VariantID: variantA, Quantity: 19}}}, nil)
		prods.EXPECT().ResolveLines(customer, []product.LineRequest{{VariantID: variantA, Quantity: cart.MaxQty}}).RunAndReturn(resolveOK)
		repo.EXPECT().SaveCart(mock.Anything).RunAndReturn(saved)

		c, err := svc.AddItem(customer, variantA, 5)
		require.NoError(t, err)
		assert.Equal(t, cart.MaxQty, c.Items[0].Quantity)
	})

	t.Run("invalid quantity", func(t *testing.T) {
		_, _, svc := newService(t)
		for _, q := range []int{0, -1, cart.MaxQty + 1} {
			_, err := svc.AddItem(customer, variantA, q)
			assert.ErrorIs(t, err, cart.ErrInvalidQty)
		}
	})

	t.Run("unavailable variant", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID("u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(customer, mock.Anything).Return([]product.CheckoutLine{{Issue: product.LineGone}}, nil)

		_, err := svc.AddItem(customer, variantA, 1)
		assert.ErrorIs(t, err, cart.ErrUnavailable)
	})

	t.Run("sold out", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID("u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(customer, mock.Anything).Return([]product.CheckoutLine{{Issue: product.LineSoldOut}}, nil)

		_, err := svc.AddItem(customer, variantA, 1)
		assert.ErrorIs(t, err, cart.ErrSoldOut)
	})

	t.Run("not enough stock", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID("u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(customer, mock.Anything).Return([]product.CheckoutLine{{Issue: product.LineLowStock, MaxQty: 1}}, nil)

		_, err := svc.AddItem(customer, variantA, 2)
		assert.ErrorIs(t, err, cart.ErrNotEnoughQty)
	})
}

func TestUpdateQty(t *testing.T) {
	stored := func() *cart.Cart {
		return &cart.Cart{UserID: "u1", Items: []cart.Item{{VariantID: variantA, Quantity: 3}, {VariantID: variantB, Quantity: 1}}}
	}

	t.Run("lowering skips the stock check", func(t *testing.T) {
		repo, _, svc := newService(t)
		repo.EXPECT().GetCartByUserID("u1").Return(stored(), nil)
		repo.EXPECT().SaveCart(mock.Anything).RunAndReturn(saved)

		c, err := svc.UpdateQty(customer, variantA, 1)
		require.NoError(t, err)
		assert.Equal(t, 1, c.Items[0].Quantity)
	})

	t.Run("zero removes the line", func(t *testing.T) {
		repo, _, svc := newService(t)
		repo.EXPECT().GetCartByUserID("u1").Return(stored(), nil)
		repo.EXPECT().SaveCart(mock.Anything).RunAndReturn(saved)

		c, err := svc.UpdateQty(customer, variantA, 0)
		require.NoError(t, err)
		require.Len(t, c.Items, 1)
		assert.Equal(t, variantB, c.Items[0].VariantID)
	})

	t.Run("unknown line", func(t *testing.T) {
		repo, _, svc := newService(t)
		repo.EXPECT().GetCartByUserID("u1").Return(stored(), nil)
		_, err := svc.UpdateQty(customer, "nope", 2)
		assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	})
}

func TestViewSkipsLinesWithIssuesInSubtotal(t *testing.T) {
	v := cart.NewView([]product.CheckoutLine{
		{UnitPrice: 100, Quantity: 2},
		{UnitPrice: 50, Quantity: 1, Issue: product.LineSoldOut},
	})
	assert.Equal(t, 200.0, v.Subtotal)
	assert.Equal(t, 3, v.Count)
	assert.True(t, v.HasIssues())
}
