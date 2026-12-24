package settings

import "context"

type SettingsRepository interface {
	// GetStoreSettings returns errs.ErrDocumentNotFound when none were saved.
	GetStoreSettings(ctx context.Context) (*StoreSettings, error)
	UpsertStoreSettings(ctx context.Context, s *StoreSettings) (*StoreSettings, error)
}
