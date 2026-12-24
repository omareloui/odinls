package cart_test

import (
	"context"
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
	variantA = "01J00000000000000000000018"
	variantB = "01J00000000000000000000019"
)

var customer = &jwtadapter.AccessClaims{ID: "u1", Role: user.NoAuthority}

func newService(t *testing.T) (*cart_mock.MockCartRepository, *product_mock.MockProductService, cart.CartService) {
	repo := cart_mock.NewMockCartRepository(t)
	prods := product_mock.NewMockProductService(t)
	return repo, prods, cart.NewCartService(repo, nil, prods)
}

func saved(_ context.Context, c *cart.Cart) (*cart.Cart, error) { return c, nil }

func resolveOK(_ context.Context, _ *jwtadapter.AccessClaims, reqs []product.LineRequest) ([]product.CheckoutLine, error) {
	out := []product.CheckoutLine{}
	for _, r := range reqs {
		out = append(out, product.CheckoutLine{VariantID: r.VariantID, Quantity: r.Quantity, UnitPrice: 100})
	}
	return out, nil
}

func TestNeedsClaims(t *testing.T) {
	_, _, svc := newService(t)
	_, err := svc.GetMyCart(t.Context(), nil)
	assert.ErrorIs(t, err, errs.ErrForbidden)
	assert.ErrorIs(t, svc.Clear(t.Context(), nil), errs.ErrForbidden)
}

func TestGetMyCartIsEmptyWhenMissing(t *testing.T) {
	repo, _, svc := newService(t)
	repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(nil, errs.ErrDocumentNotFound)

	c, err := svc.GetMyCart(t.Context(), customer)
	require.NoError(t, err)
	assert.Equal(t, "u1", c.UserID)
	assert.Empty(t, c.Items)
}

func TestAddItem(t *testing.T) {
	t.Run("new line", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(mock.Anything, customer, []product.LineRequest{{VariantID: variantA, Quantity: 2}}).RunAndReturn(resolveOK)
		repo.EXPECT().SaveCart(mock.Anything, mock.Anything).RunAndReturn(saved)

		c, err := svc.AddItem(t.Context(), customer, variantA, 2, nil)
		require.NoError(t, err)
		require.Len(t, c.Items, 1)
		assert.Equal(t, 2, c.Count())
	})

	t.Run("adds to an existing line, capped", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(&cart.Cart{UserID: "u1", Items: []cart.Item{{VariantID: variantA, Quantity: 19}}}, nil)
		prods.EXPECT().ResolveLines(mock.Anything, customer, []product.LineRequest{{VariantID: variantA, Quantity: cart.MaxQty}}).RunAndReturn(resolveOK)
		repo.EXPECT().SaveCart(mock.Anything, mock.Anything).RunAndReturn(saved)

		c, err := svc.AddItem(t.Context(), customer, variantA, 5, nil)
		require.NoError(t, err)
		assert.Equal(t, cart.MaxQty, c.Items[0].Quantity)
	})

	t.Run("invalid quantity", func(t *testing.T) {
		_, _, svc := newService(t)
		for _, q := range []int{0, -1, cart.MaxQty + 1} {
			_, err := svc.AddItem(t.Context(), customer, variantA, q, nil)
			assert.ErrorIs(t, err, cart.ErrInvalidQty)
		}
	})

	t.Run("unavailable variant", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(mock.Anything, customer, mock.Anything).Return([]product.CheckoutLine{{Issue: product.LineGone}}, nil)

		_, err := svc.AddItem(t.Context(), customer, variantA, 1, nil)
		assert.ErrorIs(t, err, cart.ErrUnavailable)
	})

	t.Run("sold out", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(mock.Anything, customer, mock.Anything).Return([]product.CheckoutLine{{Issue: product.LineSoldOut}}, nil)

		_, err := svc.AddItem(t.Context(), customer, variantA, 1, nil)
		assert.ErrorIs(t, err, cart.ErrSoldOut)
	})

	t.Run("not enough stock", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(mock.Anything, customer, mock.Anything).Return([]product.CheckoutLine{{Issue: product.LineLowStock, MaxQty: 1}}, nil)

		_, err := svc.AddItem(t.Context(), customer, variantA, 2, nil)
		assert.ErrorIs(t, err, cart.ErrNotEnoughQty)
	})
}

func TestUpdateQty(t *testing.T) {
	stored := func() *cart.Cart {
		return &cart.Cart{UserID: "u1", Items: []cart.Item{{VariantID: variantA, Quantity: 3}, {VariantID: variantB, Quantity: 1}}}
	}

	t.Run("lowering skips the stock check", func(t *testing.T) {
		repo, _, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(stored(), nil)
		repo.EXPECT().SaveCart(mock.Anything, mock.Anything).RunAndReturn(saved)

		c, err := svc.UpdateQty(t.Context(), customer, variantA, 1)
		require.NoError(t, err)
		assert.Equal(t, 1, c.Items[0].Quantity)
	})

	t.Run("zero removes the line", func(t *testing.T) {
		repo, _, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(stored(), nil)
		repo.EXPECT().SaveCart(mock.Anything, mock.Anything).RunAndReturn(saved)

		c, err := svc.UpdateQty(t.Context(), customer, variantA, 0)
		require.NoError(t, err)
		require.Len(t, c.Items, 1)
		assert.Equal(t, variantB, c.Items[0].VariantID)
	})

	t.Run("unknown line", func(t *testing.T) {
		repo, _, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(stored(), nil)
		_, err := svc.UpdateQty(t.Context(), customer, "nope", 2)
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

func TestPersonalizedLines(t *testing.T) {
	t.Run("different personalizations make separate lines", func(t *testing.T) {
		repo, prods, svc := newService(t)
		existing := &cart.Cart{UserID: "u1", Items: []cart.Item{
			{VariantID: variantA, Quantity: 1, Personalization: map[string]string{"initials": "OE"}},
		}}
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(existing, nil)
		prods.EXPECT().ResolveLines(mock.Anything, customer, []product.LineRequest{{
			VariantID: variantA, Quantity: 1, Personalization: map[string]string{"initials": "AB"},
		}}).RunAndReturn(resolveOK)
		repo.EXPECT().SaveCart(mock.Anything, mock.Anything).RunAndReturn(saved)

		c, err := svc.AddItem(t.Context(), customer, variantA, 1, map[string]string{"initials": " AB ", "empty": " "})
		require.NoError(t, err)
		require.Len(t, c.Items, 2)
		assert.NotEqual(t, c.Items[0].Key(), c.Items[1].Key())
		assert.Equal(t, map[string]string{"initials": "AB"}, c.Items[1].Personalization)
	})

	t.Run("same personalization adds to the line", func(t *testing.T) {
		repo, prods, svc := newService(t)
		vals := map[string]string{"initials": "OE"}
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(&cart.Cart{UserID: "u1", Items: []cart.Item{
			{VariantID: variantA, Quantity: 1, Personalization: vals},
		}}, nil)
		prods.EXPECT().ResolveLines(mock.Anything, customer, mock.Anything).RunAndReturn(resolveOK)
		repo.EXPECT().SaveCart(mock.Anything, mock.Anything).RunAndReturn(saved)

		c, err := svc.AddItem(t.Context(), customer, variantA, 2, map[string]string{"initials": "OE"})
		require.NoError(t, err)
		require.Len(t, c.Items, 1)
		assert.Equal(t, 3, c.Items[0].Quantity)
	})

	t.Run("invalid personalization", func(t *testing.T) {
		repo, prods, svc := newService(t)
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(nil, errs.ErrDocumentNotFound)
		prods.EXPECT().ResolveLines(mock.Anything, customer, mock.Anything).Return([]product.CheckoutLine{{
			Issue: product.LinePersonalization, IssueDetail: "Initials: required",
		}}, nil)

		_, err := svc.AddItem(t.Context(), customer, variantA, 1, nil)
		assert.ErrorIs(t, err, product.ErrInvalidPersonalization)
		assert.EqualError(t, err, "Initials: required")
	})

	t.Run("updates and removes by line key", func(t *testing.T) {
		repo, _, svc := newService(t)
		plain := cart.Item{VariantID: variantA, Quantity: 2}
		personal := cart.Item{VariantID: variantA, Quantity: 2, Personalization: map[string]string{"initials": "OE"}}
		repo.EXPECT().GetCartByUserID(mock.Anything, "u1").Return(&cart.Cart{UserID: "u1", Items: []cart.Item{plain, personal}}, nil)
		repo.EXPECT().SaveCart(mock.Anything, mock.Anything).RunAndReturn(saved)

		c, err := svc.RemoveItem(t.Context(), customer, personal.Key())
		require.NoError(t, err)
		require.Len(t, c.Items, 1)
		assert.Nil(t, c.Items[0].Personalization)
	})
}

func TestLineKey(t *testing.T) {
	assert.Equal(t, variantA, cart.LineKey(variantA, nil))
	assert.Equal(t, variantA, cart.LineKey(variantA, map[string]string{"x": ""}))
	a := cart.LineKey(variantA, map[string]string{"a": "1", "b": "2"})
	b := cart.LineKey(variantA, map[string]string{"b": "2", "a": "1"})
	assert.Equal(t, a, b)
	assert.NotEqual(t, a, cart.LineKey(variantA, map[string]string{"a": "12"}))
	// Field boundaries count: "a=1,b=2" isn't "a=1;b=2".
	assert.NotEqual(t,
		cart.LineKey(variantA, map[string]string{"a": "1;b=2"}),
		cart.LineKey(variantA, map[string]string{"a": "1", "b": "2"}))
}
