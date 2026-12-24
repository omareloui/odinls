package sql

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/cart"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
)

func TestCounters(t *testing.T) {
	tr := newTestRepo(t)

	for want := uint(1); want <= 3; want++ {
		n, err := tr.AddOneToOrder(tr.ctx)
		require.NoError(t, err)
		assert.Equal(t, want, n)
	}
	n, err := tr.AddOneToProduct(tr.ctx, "WAL")
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	n, err = tr.AddOneToProduct(tr.ctx, "BAG")
	require.NoError(t, err)
	assert.EqualValues(t, 1, n, "each category counts on its own")

	// A rolled-back bump leaves no gap.
	boom := errors.New("boom")
	err = tr.tx(tr.ctx, func(ctx context.Context) error {
		_, err := tr.AddOneToOrder(ctx)
		require.NoError(t, err)
		return boom
	})
	require.ErrorIs(t, err, boom)
	next, err := tr.AddOneToOrder(tr.ctx)
	require.NoError(t, err)
	assert.Equal(t, uint(4), next)

	// Concurrent bumps never hand out the same number.
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		seen = map[uint]bool{}
	)
	for range 20 {
		wg.Go(func() {
			n, err := tr.AddOneToOrder(tr.ctx)
			assert.NoError(t, err)
			mu.Lock()
			defer mu.Unlock()
			assert.False(t, seen[n], "duplicate %d", n)
			seen[n] = true
		})
	}
	wg.Wait()
	assert.Len(t, seen, 20)
}

func TestStoreSettings(t *testing.T) {
	tr := newTestRepo(t)

	_, err := tr.GetStoreSettings(tr.ctx)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	s, err := tr.UpsertStoreSettings(tr.ctx, &settings.StoreSettings{WhatsApp: "201001234567", PickupEnabled: true})
	require.NoError(t, err)
	assert.Equal(t, settings.StoreDocID, s.ID)
	assert.Equal(t, "201001234567", s.WhatsApp)
	assert.True(t, s.PickupEnabled)
	assert.False(t, s.UpdatedAt.IsZero())

	s.WhatsApp = ""
	s.SiteURL = "https://odin.example"
	s, err = tr.UpsertStoreSettings(tr.ctx, s)
	require.NoError(t, err)
	assert.Empty(t, s.WhatsApp)
	assert.Equal(t, "https://odin.example", s.SiteURL)
	assert.Equal(t, 1, tr.count("store_settings"))
}

func TestShippingZones(t *testing.T) {
	tr := newTestRepo(t)

	_, err := tr.GetShippingZone(tr.ctx, shipping.Alexandria)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	z, err := tr.UpsertShippingZone(tr.ctx, &shipping.Zone{Governorate: shipping.Alexandria, Fee: 50, Enabled: true, EstimatedDays: 3})
	require.NoError(t, err)
	assert.Equal(t, 50.0, z.Fee)
	assert.True(t, z.Enabled)

	z.Fee = 0
	z.Enabled = false
	z, err = tr.UpsertShippingZone(tr.ctx, z)
	require.NoError(t, err)
	assert.Zero(t, z.Fee)
	assert.False(t, z.Enabled)

	zones, err := tr.GetShippingZones(tr.ctx)
	require.NoError(t, err)
	require.Len(t, zones, 1)
	assert.Equal(t, shipping.Alexandria, zones[0].Governorate)
}

func TestCart(t *testing.T) {
	tr := newTestRepo(t)
	u := tr.user()

	_, err := tr.GetCartByUserID(tr.ctx, u.ID)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	v1, v2 := ids.New(), ids.New()
	c, err := tr.SaveCart(tr.ctx, &cart.Cart{UserID: u.ID, Items: []cart.Item{
		{VariantID: v1, Quantity: 2},
		{VariantID: v1, Quantity: 1, Personalization: map[string]string{"initials": "AL"}},
		{VariantID: v2, Quantity: 3},
	}})
	require.NoError(t, err)
	assert.Equal(t, u.ID, c.UserID)
	require.Len(t, c.Items, 3)
	assert.Equal(t, map[string]string{"initials": "AL"}, c.Items[1].Personalization)
	assert.Equal(t, 6, c.Count())
	assert.False(t, c.Items[0].AddedAt.IsZero())

	c.Items = c.Items[2:]
	c, err = tr.SaveCart(tr.ctx, c)
	require.NoError(t, err)
	require.Len(t, c.Items, 1)
	assert.Equal(t, v2, c.Items[0].VariantID)

	require.NoError(t, tr.DeleteCartByUserID(tr.ctx, u.ID))
	_, err = tr.GetCartByUserID(tr.ctx, u.ID)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	assert.Equal(t, 0, tr.count("cart_items"))
	require.NoError(t, tr.DeleteCartByUserID(tr.ctx, u.ID), "deleting no cart is fine")

	_, err = tr.SaveCart(tr.ctx, &cart.Cart{UserID: ids.New()})
	assert.ErrorIs(t, err, errs.ErrInvalidID, "unknown user")
	_, err = tr.GetCartByUserID(tr.ctx, "nope")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
}
