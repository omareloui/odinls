package shipping

type ShippingRepository interface {
	// GetShippingZones returns the saved zones (governorates never saved are
	// missing).
	GetShippingZones() ([]Zone, error)
	// GetShippingZone returns errs.ErrDocumentNotFound for a governorate
	// that was never saved.
	GetShippingZone(gov Governorate) (*Zone, error)
	UpsertShippingZone(z *Zone) (*Zone, error)
}
