package product_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const unknownVariant = "01J00000000000000000000026"

func TestResolveLines(t *testing.T) {
	d := newDeps(t)
	p := catalogProduct() // variant A visible (300, 30% deposit), B hidden
	stocked := catalogProduct()
	stocked.ID = "01J00000000000000000000003"
	stocked.Variants = []product.Variant{
		{ID: "01J00000000000000000000022", Name: "Tan", Suffix: "tan", Price: 150, StockMode: product.InStock, StockQty: 2},
		{ID: "01J00000000000000000000023", Name: "Red", Suffix: "red", Price: 150, StockMode: product.InStock, StockQty: 0},
	}
	unpublished := catalogProduct()
	unpublished.ID = "01J00000000000000000000004"
	unpublished.Published = false
	unpublished.Variants = []product.Variant{{ID: "01J00000000000000000000024", Name: "Grey", Suffix: "gry", Price: 99}}

	d.repo.EXPECT().GetProductsByVariantIDs(mock.Anything, mock.Anything).Return([]product.Product{*p, *stocked, *unpublished}, nil)

	lines, err := d.svc.ResolveLines(t.Context(), nil, []product.LineRequest{
		{VariantID: variantA, Quantity: 2},
		{VariantID: variantB, Quantity: 1},
		{VariantID: "01J00000000000000000000022", Quantity: 3},
		{VariantID: "01J00000000000000000000023", Quantity: 1},
		{VariantID: "01J00000000000000000000024", Quantity: 1},
		{VariantID: unknownVariant, Quantity: 1},
	})
	require.NoError(t, err)
	require.Len(t, lines, 6)

	a := lines[0]
	assert.True(t, a.OK())
	assert.Equal(t, 300.0, a.UnitPrice)
	assert.Equal(t, 600.0, a.Total())
	assert.Equal(t, 30.0, a.DepositPercent)
	assert.Equal(t, "BAGS003-blk", a.SKU)
	assert.Equal(t, "minimal-wallet", a.ProductSlug)
	assert.Zero(t, a.MaxQty, "made to order has no limit")

	assert.Equal(t, product.LineGone, lines[1].Issue, "hidden variant")
	assert.Equal(t, product.LineLowStock, lines[2].Issue)
	assert.Equal(t, 2, lines[2].MaxQty)
	assert.Equal(t, product.LineSoldOut, lines[3].Issue)
	assert.Equal(t, product.LineGone, lines[4].Issue, "unpublished product")
	assert.Equal(t, product.LineGone, lines[5].Issue, "unknown variant")
}

// stockRepo is an atomic in-memory stock store, standing in for the
// filtered $inc of the Mongo repository.
type stockRepo struct {
	mu    sync.Mutex
	stock map[string]int
}

func (s *stockRepo) dec(_ context.Context, id string, qty int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stock[id] < qty {
		return product.ErrOutOfStock
	}
	s.stock[id] -= qty
	return nil
}

func (s *stockRepo) inc(_ context.Context, id string, qty int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stock[id] += qty
	return nil
}

func TestReserveStockLastUnitRace(t *testing.T) {
	d := newDeps(t)
	st := &stockRepo{stock: map[string]int{variantA: 1}}
	d.repo.EXPECT().DecrementVariantStock(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(st.dec)

	line := product.CheckoutLine{VariantID: variantA, Quantity: 1, StockMode: product.InStock}

	const buyers = 8
	var ok, failed atomic.Int32
	var wg sync.WaitGroup
	for range buyers {
		wg.Go(func() {
			err := d.svc.ReserveStock(t.Context(), []product.CheckoutLine{line})
			if err == nil {
				ok.Add(1)
				return
			}
			assert.ErrorIs(t, err, product.ErrOutOfStock)
			failed.Add(1)
		})
	}
	wg.Wait()

	assert.Equal(t, int32(1), ok.Load(), "exactly one buyer gets the last unit")
	assert.Equal(t, int32(buyers-1), failed.Load())
	assert.Zero(t, st.stock[variantA])
}

func TestReserveStockIsAllOrNothing(t *testing.T) {
	d := newDeps(t)
	st := &stockRepo{stock: map[string]int{variantA: 5, variantB: 0}}
	d.repo.EXPECT().DecrementVariantStock(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(st.dec)
	d.repo.EXPECT().IncrementVariantStock(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(st.inc)

	err := d.svc.ReserveStock(t.Context(), []product.CheckoutLine{
		{VariantID: variantA, Quantity: 2, StockMode: product.InStock},
		{VariantID: "made-to-order", Quantity: 9, StockMode: product.MadeToOrder},
		{VariantID: variantB, Quantity: 1, StockMode: product.InStock},
	})
	assert.ErrorIs(t, err, product.ErrOutOfStock)
	assert.Equal(t, 5, st.stock[variantA], "the first line's units are given back")
}
