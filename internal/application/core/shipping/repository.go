package shipping

import "context"

type ShippingRepository interface {
	// GetShippingZones returns the saved zones (governorates never saved are
	// missing).
	GetShippingZones(ctx context.Context) ([]Zone, error)
	// GetShippingZone returns errs.ErrDocumentNotFound for a governorate
	// that was never saved.
	GetShippingZone(ctx context.Context, gov Governorate) (*Zone, error)
	UpsertShippingZone(ctx context.Context, z *Zone) (*Zone, error)
}
