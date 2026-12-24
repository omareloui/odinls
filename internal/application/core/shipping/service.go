package shipping

import jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"

type ShippingService interface {
	// GetZones lists every governorate's zone, alphabetically; governorates
	// never saved come back disabled. Staff only.
	GetZones(claims *jwtadapter.AccessClaims) ([]Zone, error)
	// UpdateZone saves a governorate's zone. Admins only.
	UpdateZone(claims *jwtadapter.AccessClaims, z *Zone) (*Zone, error)

	// Public methods (no claims).

	// GetDeliveryZones lists the enabled zones, alphabetically.
	GetDeliveryZones() ([]Zone, error)
	// PickupAvailable reports whether atelier pickup is offered.
	PickupAvailable() bool
	// Quote prices shipping by method; gov is only used for delivery. It
	// returns ErrNotDeliverable or ErrPickupUnavailable when the option
	// isn't offered.
	Quote(method Method, gov Governorate) (*Quote, error)
}
