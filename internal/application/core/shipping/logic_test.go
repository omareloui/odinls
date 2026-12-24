package shipping_test

import (
	"context"
	"testing"

	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/settings"
	settings_mock "github.com/omareloui/odinls/internal/application/core/settings/mocks"
	"github.com/omareloui/odinls/internal/application/core/shipping"
	shipping_mock "github.com/omareloui/odinls/internal/application/core/shipping/mocks"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var (
	adminClaims     = &jwtadapter.AccessClaims{ID: "a", Role: user.Admin}
	moderatorClaims = &jwtadapter.AccessClaims{ID: "m", Role: user.Moderator}
	customerClaims  = &jwtadapter.AccessClaims{ID: "u", Role: user.NoAuthority}
)

func newService(t *testing.T) (*shipping_mock.MockShippingRepository, *settings_mock.MockSettingsService, shipping.ShippingService) {
	repo := shipping_mock.NewMockShippingRepository(t)
	st := settings_mock.NewMockSettingsService(t)
	return repo, st, shipping.NewShippingService(repo, nil, st, formmap.NewValidator(), conformadaptor.NewSanitizer())
}

func TestGetZonesListsEveryGovernorate(t *testing.T) {
	repo, _, svc := newService(t)
	repo.EXPECT().GetShippingZones(mock.Anything).Return([]shipping.Zone{{Governorate: shipping.Giza, Fee: 60, Enabled: true}}, nil)

	_, err := svc.GetZones(t.Context(), customerClaims)
	assert.ErrorIs(t, err, errs.ErrForbidden)

	zones, err := svc.GetZones(t.Context(), moderatorClaims)
	require.NoError(t, err)
	assert.Len(t, zones, len(shipping.Governorates()))
	for _, z := range zones {
		if z.Governorate == shipping.Giza {
			assert.True(t, z.Enabled)
			assert.Equal(t, 60.0, z.Fee)
		} else {
			assert.False(t, z.Enabled)
		}
	}
}

func TestUpdateZone(t *testing.T) {
	repo, _, svc := newService(t)

	_, err := svc.UpdateZone(t.Context(), moderatorClaims, &shipping.Zone{Governorate: shipping.Cairo})
	assert.ErrorIs(t, err, errs.ErrForbidden)

	_, err = svc.UpdateZone(t.Context(), adminClaims, &shipping.Zone{Governorate: "ATLANTIS"})
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	_, err = svc.UpdateZone(t.Context(), adminClaims, &shipping.Zone{Governorate: shipping.Cairo, Fee: -1})
	var verr *formmap.ValidationError
	assert.ErrorAs(t, err, &verr)

	repo.EXPECT().UpsertShippingZone(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, z *shipping.Zone) (*shipping.Zone, error) { return z, nil })
	z, err := svc.UpdateZone(t.Context(), adminClaims, &shipping.Zone{Governorate: shipping.Cairo, Fee: 50, Enabled: true})
	require.NoError(t, err)
	assert.False(t, z.UpdatedAt.IsZero())
}

func TestQuote(t *testing.T) {
	t.Run("delivery to an enabled zone", func(t *testing.T) {
		repo, _, svc := newService(t)
		repo.EXPECT().GetShippingZone(mock.Anything, shipping.Cairo).Return(&shipping.Zone{Governorate: shipping.Cairo, Fee: 50, Enabled: true, EstimatedDays: 2}, nil)
		q, err := svc.Quote(t.Context(), shipping.Delivery, shipping.Cairo)
		require.NoError(t, err)
		assert.Equal(t, 50.0, q.Fee)
		assert.Equal(t, 2, q.EstimatedDays)
	})

	t.Run("disabled or unknown zones", func(t *testing.T) {
		repo, _, svc := newService(t)
		repo.EXPECT().GetShippingZone(mock.Anything, shipping.Giza).Return(&shipping.Zone{Governorate: shipping.Giza, Fee: 50}, nil)
		repo.EXPECT().GetShippingZone(mock.Anything, shipping.Suez).Return(nil, errs.ErrDocumentNotFound)
		for _, g := range []shipping.Governorate{shipping.Giza, shipping.Suez, "ATLANTIS"} {
			_, err := svc.Quote(t.Context(), shipping.Delivery, g)
			assert.ErrorIs(t, err, shipping.ErrNotDeliverable, g)
		}
	})

	t.Run("pickup needs it enabled and an address", func(t *testing.T) {
		_, st, svc := newService(t)
		st.EXPECT().GetStoreSettings(mock.Anything, mock.Anything).Return(&settings.StoreSettings{PickupEnabled: true}, nil).Once()
		_, err := svc.Quote(t.Context(), shipping.Pickup, "")
		assert.ErrorIs(t, err, shipping.ErrPickupUnavailable)

		st.EXPECT().GetStoreSettings(mock.Anything, mock.Anything).Return(&settings.StoreSettings{PickupEnabled: true, Address: "12 St"}, nil).Once()
		q, err := svc.Quote(t.Context(), shipping.Pickup, "")
		require.NoError(t, err)
		assert.Zero(t, q.Fee)
	})

	t.Run("unknown method", func(t *testing.T) {
		_, _, svc := newService(t)
		_, err := svc.Quote(t.Context(), "TELEPORT", "")
		assert.ErrorIs(t, err, shipping.ErrInvalidMethod)
	})
}
