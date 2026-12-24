package sql

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
)

func TestProductCRUD(t *testing.T) {
	tr := newTestRepo(t)
	sup := tr.supplier()
	m1, m2 := tr.material(sup.ID), tr.material(sup.ID)

	p := tr.product(func(p *product.Product) {
		p.Number = 7
		p.Images = []product.Image{{ID: "img1", Sizes: map[string]string{"sm": "/a.webp"}}}
		p.Personalization = []product.PersonalizationField{{Key: "initials", Label: "Initials", Kind: product.PersonalizationText, MaxLen: 3}}
		p.SlugHistory = []string{"old-b", "old-a"}
		p.Variants = []product.Variant{
			variant("black", func(v *product.Variant) {
				v.MaterialUsage = []product.MaterialUsage{{MaterialID: m1.ID, Quantity: 1.5}, {MaterialID: m2.ID, Quantity: 2}}
			}),
			variant("brown", func(v *product.Variant) { v.StockMode = product.InStock; v.StockQty = 4 }),
		}
	})
	assert.True(t, ids.Valid(p.ID))
	assert.EqualValues(t, 7, p.Number)
	assert.Equal(t, []string{"old-b", "old-a"}, p.SlugHistory, "history keeps its order")
	assert.Len(t, p.Images, 1)
	assert.Len(t, p.Personalization, 1)
	require.Len(t, p.Variants, 2)
	black, brown := p.Variants[0], p.Variants[1]
	assert.True(t, ids.Valid(black.ID))
	assert.Equal(t, "black", black.Suffix)
	assert.Equal(t, map[string]string{"color": "black"}, black.Options)
	assert.Equal(t, 70.0, black.WholesalePrice)
	require.Len(t, black.MaterialUsage, 2)
	assert.Equal(t, m1.ID, black.MaterialUsage[0].MaterialID)
	assert.Nil(t, black.MaterialUsage[0].Material, "not populated unless asked")
	assert.Equal(t, 4, brown.StockQty)

	// Material population (never worked on Mongo).
	got, err := tr.GetProductByID(tr.ctx, p.ID, product.WithPopulatedUserMaterial)
	require.NoError(t, err)
	require.NotNil(t, got.Variants[0].MaterialUsage[1].Material)
	assert.Equal(t, m2.Name, got.Variants[0].MaterialUsage[1].Material.Name)
	assert.Greater(t, got.Variants[0].MaterialCost(), 0.0)

	got, err = tr.GetProductByVariantID(tr.ctx, brown.ID)
	require.NoError(t, err)
	assert.Equal(t, p.ID, got.ID)

	// Update: variants are upserted by id (kept ids stay valid for carts and
	// orders), gone ones deleted, new ones get ids.
	upd := *got
	upd.Name = "Renamed"
	upd.Images = nil
	upd.Variants = []product.Variant{brown, variant("tan")}
	upd.Variants[0].Price = 150
	upd.SlugHistory = []string{"old-a"}
	updated, err := tr.UpdateProductByID(tr.ctx, p.ID, &upd)
	require.NoError(t, err)
	assert.Equal(t, "Renamed", updated.Name)
	assert.Equal(t, p.CreatedAt, updated.CreatedAt)
	assert.Equal(t, []string{"old-a"}, updated.SlugHistory)
	require.Len(t, updated.Variants, 2)
	assert.Equal(t, brown.ID, updated.Variants[0].ID)
	assert.Equal(t, 150.0, updated.Variants[0].Price)
	assert.True(t, ids.Valid(updated.Variants[1].ID))
	_, err = tr.GetProductByVariantID(tr.ctx, black.ID)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	assert.Equal(t, 0, tr.count("variant_materials"), "the deleted variant's usage goes with it")

	// Images.
	imgs := []product.Image{{ID: "p1"}, {ID: "p2"}}
	updated, err = tr.UpdateProductImages(tr.ctx, p.ID, imgs, map[string][]product.Image{brown.ID: {{ID: "v1"}}})
	require.NoError(t, err)
	assert.Len(t, updated.Images, 2)
	assert.Equal(t, "v1", updated.Variants[0].Images[0].ID)
	assert.Empty(t, updated.Variants[1].Images)

	all, err := tr.GetProducts(tr.ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestProductErrors(t *testing.T) {
	tr := newTestRepo(t)
	p := tr.product()

	_, err := tr.CreateProduct(tr.ctx, &product.Product{Name: "Dup", Category: product.Bags, Slug: p.Slug, Variants: []product.Variant{variant("a")}})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "slugs are unique")
	assert.Equal(t, 1, tr.count("products"), "the failed create left nothing")

	_, err = tr.CreateProduct(tr.ctx, &product.Product{
		Name: "No material", Category: product.Bags, Slug: "nm",
		Variants: []product.Variant{variant("a", func(v *product.Variant) {
			v.MaterialUsage = []product.MaterialUsage{{MaterialID: ids.New(), Quantity: 1}}
		})},
	})
	assert.ErrorIs(t, err, errs.ErrInvalidID, "unknown material")
	assert.Equal(t, 1, tr.count("products"))

	// A variant can't move to another product.
	other := tr.product()
	upd := *other
	upd.Variants = []product.Variant{p.Variants[0]}
	_, err = tr.UpdateProductByID(tr.ctx, other.ID, &upd)
	assert.ErrorIs(t, err, errs.ErrInvalidID)

	_, err = tr.GetProductByID(tr.ctx, ids.New())
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.GetProductByID(tr.ctx, "bad")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
	_, err = tr.UpdateProductByID(tr.ctx, ids.New(), &upd)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.UpdateProductImages(tr.ctx, ids.New(), nil, nil)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
}

func TestProductSlugs(t *testing.T) {
	tr := newTestRepo(t)
	a := tr.product(func(p *product.Product) { p.Slug = "wallet"; p.SlugHistory = []string{"old-wallet", "card-holder"} })
	b := tr.product(func(p *product.Product) { p.Slug = "card-holder" })

	got, err := tr.GetProductBySlug(tr.ctx, "old-wallet")
	require.NoError(t, err)
	assert.Equal(t, a.ID, got.ID)
	got, err = tr.GetProductBySlug(tr.ctx, "card-holder")
	require.NoError(t, err)
	assert.Equal(t, b.ID, got.ID, "a current slug wins over a past one")
	got, err = tr.GetPublishedProductBySlug(tr.ctx, "card-holder")
	require.NoError(t, err)
	assert.Equal(t, b.ID, got.ID)
	_, err = tr.GetProductBySlug(tr.ctx, "nope")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	for _, tc := range []struct {
		slug, exclude string
		taken         bool
	}{
		{"wallet", "", true},
		{"wallet", a.ID, false},
		{"old-wallet", "", true},
		{"old-wallet", a.ID, false},
		{"old-wallet", b.ID, true},
		{"free", "", false},
	} {
		taken, err := tr.SlugTaken(tr.ctx, tc.slug, tc.exclude)
		require.NoError(t, err)
		assert.Equal(t, tc.taken, taken, "%s excluding %q", tc.slug, tc.exclude)
	}
	_, err = tr.SlugTaken(tr.ctx, "x", "bad")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
}

func TestCatalog(t *testing.T) {
	tr := newTestRepo(t)
	sup := tr.supplier()
	mat := tr.material(sup.ID)

	withUsage := func(v *product.Variant) {
		v.MaterialUsage = []product.MaterialUsage{{MaterialID: mat.ID, Quantity: 1}}
	}
	bifold := tr.product(func(p *product.Product) {
		p.Name, p.Description, p.Category = "Bifold Wallet", "Slim vegetable-tanned leather wallet", product.Wallets
		p.Images = []product.Image{{ID: "b2", Order: 2}, {ID: "b1", Order: 1}}
		p.Variants = []product.Variant{
			variant("black", withUsage),
			variant("secret", func(v *product.Variant) { v.Hidden = true }),
		}
	})
	card := tr.product(func(p *product.Product) {
		p.Name, p.Description, p.Category, p.Featured = "Card Holder", "Minimal card wallet", product.Wallets, true
		p.Images = []product.Image{{ID: "c1"}}
	})
	tote := tr.product(func(p *product.Product) {
		p.Name, p.Description, p.Category = "Tote Bag", "Roomy everyday bag", product.Bags
	})
	tr.product(func(p *product.Product) { p.Name = "Draft Wallet"; p.Published = false })
	tr.product(func(p *product.Product) {
		p.Name = "Hidden Wallet"
		p.Variants = []product.Variant{variant("x", func(v *product.Variant) { v.Hidden = true })}
	})

	ids := func(ps []product.Product) []string {
		out := make([]string, len(ps))
		for i := range ps {
			out[i] = ps[i].ID
		}
		return out
	}

	// Featured first, then newest.
	prods, total, err := tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{}, product.Page{})
	require.NoError(t, err)
	assert.Equal(t, 3, total, "drafts and products without a visible variant are left out")
	assert.Equal(t, []string{card.ID, tote.ID, bifold.ID}, ids(prods))

	// Hidden variants and material usage never reach the storefront;
	// wholesale prices are the service's to strip.
	got := prods[2]
	require.Len(t, got.Variants, 1)
	assert.Equal(t, "black", got.Variants[0].Suffix)
	assert.Empty(t, got.Variants[0].MaterialUsage)
	assert.Equal(t, 70.0, got.Variants[0].WholesalePrice)

	// Paging.
	prods, total, err = tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{}, product.Page{Number: 2, Size: 2})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	assert.Equal(t, []string{bifold.ID}, ids(prods))

	// Filters.
	prods, total, err = tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{Category: product.Bags}, product.Page{})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, []string{tote.ID}, ids(prods))
	prods, _, err = tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{FeaturedOnly: true}, product.Page{})
	require.NoError(t, err)
	assert.Equal(t, []string{card.ID}, ids(prods))

	// Search: prefix words over name and description, ranked.
	prods, total, err = tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{Query: "wall"}, product.Page{})
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.ElementsMatch(t, []string{bifold.ID, card.ID}, ids(prods))
	prods, total, err = tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{Query: "vegetable wallet"}, product.Page{})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, []string{bifold.ID}, ids(prods))
	_, total, err = tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{Query: "draft"}, product.Page{})
	require.NoError(t, err)
	assert.Zero(t, total, "search keeps the published filter")
	_, total, err = tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{Query: `"); DROP TABLE products; --`}, product.Page{})
	require.NoError(t, err)
	assert.Zero(t, total)

	// The search index follows renames.
	upd, err := tr.GetProductByID(tr.ctx, tote.ID)
	require.NoError(t, err)
	upd.Name = "Weekender Duffel"
	_, err = tr.UpdateProductByID(tr.ctx, tote.ID, upd)
	require.NoError(t, err)
	prods, _, err = tr.FindPublishedProducts(tr.ctx, product.CatalogFilter{Query: "duffel"}, product.Page{})
	require.NoError(t, err)
	assert.Equal(t, []string{tote.ID}, ids(prods))

	// Published by slug is stripped too, and skips drafts.
	pub, err := tr.GetPublishedProductBySlug(tr.ctx, bifold.Slug)
	require.NoError(t, err)
	require.Len(t, pub.Variants, 1)
	assert.Empty(t, pub.Variants[0].MaterialUsage)

	// Categories: counts, and the cover of the top product.
	cats, err := tr.GetPublishedCategories(tr.ctx)
	require.NoError(t, err)
	require.Len(t, cats, 2)
	assert.Equal(t, product.Wallets, cats[0].Category)
	assert.Equal(t, 2, cats[0].Count)
	assert.Equal(t, "c1", cats[0].Cover.ID, "the featured product's cover")
	assert.Equal(t, product.Bags, cats[1].Category)
	assert.Equal(t, 1, cats[1].Count)

	// By variant ids: every variant (hidden ones too), no usage; bad ids
	// match nothing.
	byVariant, err := tr.GetProductsByVariantIDs(tr.ctx, []string{bifold.Variants[1].ID, "bad", card.Variants[0].ID})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{bifold.ID, card.ID}, ids(byVariant))
	for _, p := range byVariant {
		if p.ID == bifold.ID {
			require.Len(t, p.Variants, 2)
			assert.Empty(t, p.Variants[0].MaterialUsage)
		}
	}
	none, err := tr.GetProductsByVariantIDs(tr.ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, none)
}

func TestVariantStock(t *testing.T) {
	tr := newTestRepo(t)
	p := tr.product(func(p *product.Product) {
		p.Variants = []product.Variant{
			variant("stock", func(v *product.Variant) { v.StockMode = product.InStock; v.StockQty = 5 }),
			variant("mto"),
		}
	})
	stock, mto := p.Variants[0].ID, p.Variants[1].ID

	qty := func() int {
		t.Helper()
		got, err := tr.GetProductByVariantID(tr.ctx, stock)
		require.NoError(t, err)
		return got.Variants[0].StockQty
	}

	// 20 parallel buyers of 1 unit: exactly 5 get one.
	var ok, out atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			err := tr.DecrementVariantStock(tr.ctx, stock, 1)
			switch {
			case err == nil:
				ok.Add(1)
			case assert.ErrorIs(t, err, product.ErrOutOfStock):
				out.Add(1)
			}
		})
	}
	wg.Wait()
	assert.EqualValues(t, 5, ok.Load(), "never oversold")
	assert.EqualValues(t, 15, out.Load())
	assert.Zero(t, qty())

	require.NoError(t, tr.IncrementVariantStock(tr.ctx, stock, 3))
	assert.Equal(t, 3, qty())
	assert.ErrorIs(t, tr.DecrementVariantStock(tr.ctx, stock, 4), product.ErrOutOfStock)
	require.NoError(t, tr.DecrementVariantStock(tr.ctx, stock, 3))
	assert.Zero(t, qty())

	assert.ErrorIs(t, tr.DecrementVariantStock(tr.ctx, mto, 1), product.ErrOutOfStock, "made to order has no stock")
	assert.ErrorIs(t, tr.IncrementVariantStock(tr.ctx, mto, 1), errs.ErrDocumentNotFound)
	assert.ErrorIs(t, tr.DecrementVariantStock(tr.ctx, "bad", 1), errs.ErrInvalidID)
}
