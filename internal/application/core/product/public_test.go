package product_test

import (
	"github.com/stretchr/testify/mock"
	"testing"
	"time"

	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func catalogProduct() *product.Product {
	p := storedProduct()
	p.Published = true
	p.DepositPercent = 30
	p.Variants[0].WholesalePrice = 200
	p.Variants[0].TimeToCraft = 9 * time.Hour
	p.Variants[1].Hidden = true
	return p
}

func TestGetPublishedProductBySlugHidesStaffData(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetPublishedProductBySlug(mock.Anything, "minimal-wallet").Return(catalogProduct(), nil)

	got, redirect, err := d.svc.GetPublishedProductBySlug(t.Context(), nil, "minimal-wallet")
	require.NoError(t, err)
	assert.Empty(t, redirect)
	require.Len(t, got.Variants, 1, "hidden variants are dropped")
	v := got.Variants[0]
	assert.Equal(t, variantA, v.ID)
	assert.Equal(t, 300.0, v.UnitPrice, "anonymous visitors see retail")
	assert.False(t, got.Wholesale)
	assert.Equal(t, 2, v.LeadTimeDays, "9h of crafting is ~2 days")
	assert.Equal(t, "b", v.Images[0].ID, "variant images override the product's")
}

func TestGetPublishedProductBySlugRedirectsOldSlugs(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetPublishedProductBySlug(mock.Anything, "old-wallet").Return(catalogProduct(), nil)

	_, redirect, err := d.svc.GetPublishedProductBySlug(t.Context(), nil, "Old-Wallet ")
	require.NoError(t, err)
	assert.Equal(t, "minimal-wallet", redirect)
}

func TestGetPublishedProductBySlugWithoutVisibleVariants(t *testing.T) {
	d := newDeps(t)
	p := catalogProduct()
	p.Variants[0].Hidden = true
	d.repo.EXPECT().GetPublishedProductBySlug(mock.Anything, "minimal-wallet").Return(p, nil)

	_, _, err := d.svc.GetPublishedProductBySlug(t.Context(), nil, "minimal-wallet")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
}

func TestWholesaleClientsSeeWholesalePrices(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().GetPublishedProductBySlug(mock.Anything, "minimal-wallet").Return(catalogProduct(), nil)
	d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).
		Return(&client.Client{WholesaleAsDefault: true}, nil)

	got, _, err := d.svc.GetPublishedProductBySlug(t.Context(), customerClaims, "minimal-wallet")
	require.NoError(t, err)
	assert.Equal(t, 200.0, got.Variants[0].UnitPrice)
	assert.True(t, got.Wholesale)
}

func TestCustomersWithoutClientSeeRetail(t *testing.T) {
	d := newDeps(t)
	d.repo.EXPECT().FindPublishedProducts(mock.Anything, product.CatalogFilter{Query: "wallet"}, product.Page{Number: 1, Size: 24}).
		Return([]product.Product{*catalogProduct()}, 1, nil)
	d.clients.EXPECT().GetClientByUserID(mock.Anything, customerClaims, customerClaims.ID).Return(nil, errs.ErrDocumentNotFound)

	got, total, err := d.svc.GetPublishedProducts(t.Context(), customerClaims, product.CatalogFilter{Query: "  wallet "}, product.Page{Number: 1, Size: 24})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, 300.0, got[0].Variants[0].UnitPrice)
}

func TestGetPublishedProductsUnknownCategory(t *testing.T) {
	d := newDeps(t)
	got, total, err := d.svc.GetPublishedProducts(t.Context(), nil, product.CatalogFilter{Category: "NOPE"}, product.Page{})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Zero(t, total)
}

func TestPublicVariantAvailability(t *testing.T) {
	d := newDeps(t)
	p := catalogProduct()
	p.Variants[0].StockMode = product.InStock
	p.Variants[0].StockQty = 0
	d.repo.EXPECT().GetPublishedProductBySlug(mock.Anything, "minimal-wallet").Return(p, nil)

	got, _, err := d.svc.GetPublishedProductBySlug(t.Context(), nil, "minimal-wallet")
	require.NoError(t, err)
	assert.False(t, got.Variants[0].Available)
	assert.False(t, got.Available())
}
