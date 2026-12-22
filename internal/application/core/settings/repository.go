package settings

type SettingsRepository interface {
	// GetStoreSettings returns errs.ErrDocumentNotFound when none were saved.
	GetStoreSettings() (*StoreSettings, error)
	UpsertStoreSettings(s *StoreSettings) (*StoreSettings, error)
}
