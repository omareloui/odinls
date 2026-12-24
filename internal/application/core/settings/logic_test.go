package settings_test

import (
	"context"
	"testing"

	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/settings"
	settings_mock "github.com/omareloui/odinls/internal/application/core/settings/mocks"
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
)

func newService(t *testing.T) (*settings_mock.MockSettingsRepository, settings.SettingsService) {
	repo := settings_mock.NewMockSettingsRepository(t)
	return repo, settings.NewSettingsService(repo, formmap.NewValidator(), conformadaptor.NewSanitizer())
}

func TestGetStoreSettingsDefaultsToEmpty(t *testing.T) {
	repo, svc := newService(t)
	repo.EXPECT().GetStoreSettings(mock.Anything).Return(nil, errs.ErrDocumentNotFound).Once()

	got, err := svc.GetStoreSettings(t.Context(), nil)
	require.NoError(t, err)
	assert.Empty(t, got.Email)

	// Cached: no second repository call.
	_, err = svc.GetStoreSettings(t.Context(), nil)
	require.NoError(t, err)
}

func TestUpdateStoreSettingsIsAdminOnly(t *testing.T) {
	_, svc := newService(t)
	for _, c := range []*jwtadapter.AccessClaims{nil, moderatorClaims} {
		_, err := svc.UpdateStoreSettings(t.Context(), c, &settings.StoreSettings{})
		assert.ErrorIs(t, err, errs.ErrForbidden)
	}
}

func TestUpdateStoreSettingsValidates(t *testing.T) {
	_, svc := newService(t)
	_, err := svc.UpdateStoreSettings(t.Context(), adminClaims, &settings.StoreSettings{Instagram: "not a url"})
	var verr *formmap.ValidationError
	assert.ErrorAs(t, err, &verr)
}

func TestUpdateStoreSettingsSavesAndRefreshesCache(t *testing.T) {
	repo, svc := newService(t)
	repo.EXPECT().UpsertStoreSettings(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, s *settings.StoreSettings) (*settings.StoreSettings, error) {
		return s, nil
	})

	saved, err := svc.UpdateStoreSettings(t.Context(), adminClaims, &settings.StoreSettings{
		WhatsApp: "+20 100 123 4567",
		SiteURL:  "https://odin.example/",
	})
	require.NoError(t, err)
	assert.Equal(t, settings.StoreDocID, saved.ID)
	assert.Equal(t, "201001234567", saved.WhatsApp)
	assert.Equal(t, "https://odin.example", saved.SiteURL)

	got, err := svc.GetStoreSettings(t.Context(), nil)
	require.NoError(t, err)
	assert.Equal(t, "201001234567", got.WhatsApp, "served from the refreshed cache")
	assert.Equal(t, "https://wa.me/201001234567", got.WhatsAppURL())
	assert.Equal(t, "https://odin.example/products", got.AbsURL("/products"))
}
