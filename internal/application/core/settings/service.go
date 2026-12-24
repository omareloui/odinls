package settings

import "context"

import jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"

type SettingsService interface {
	// GetStoreSettings returns the store settings. They're public, so claims
	// may be nil. Missing settings come back empty, not as an error.
	GetStoreSettings(ctx context.Context, claims *jwtadapter.AccessClaims) (*StoreSettings, error)
	// UpdateStoreSettings replaces the store settings. Admins only.
	UpdateStoreSettings(ctx context.Context, claims *jwtadapter.AccessClaims, s *StoreSettings) (*StoreSettings, error)
}
