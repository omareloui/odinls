package shipping

import (
	"context"
	"errors"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

var (
	ErrInvalidMethod     = errors.New("invalid shipping method")
	ErrNotDeliverable    = errors.New("delivery isn't available to this governorate")
	ErrPickupUnavailable = errors.New("atelier pickup isn't available")
)

// StoreSettingsReader reads the store settings (pickup availability).
// settings.SettingsService implements it.
type StoreSettingsReader interface {
	GetStoreSettings(claims *jwtadapter.AccessClaims) (*settings.StoreSettings, error)
}

type shippingService struct {
	repo      ShippingRepository
	settings  StoreSettingsReader
	validator interfaces.Validator
	sanitizer interfaces.Sanitizer
}

func NewShippingService(repo ShippingRepository, st StoreSettingsReader, validator interfaces.Validator, sanitizer interfaces.Sanitizer) *shippingService {
	return &shippingService{repo: repo, settings: st, validator: validator, sanitizer: sanitizer}
}

func (s *shippingService) GetZones(claims *jwtadapter.AccessClaims) ([]Zone, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}
	return s.allZones()
}

func (s *shippingService) allZones() ([]Zone, error) {
	saved, err := s.repo.GetShippingZones()
	if err != nil {
		return nil, err
	}
	byGov := make(map[Governorate]Zone, len(saved))
	for _, z := range saved {
		byGov[z.Governorate] = z
	}

	out := make([]Zone, 0, len(governorateNames))
	for _, g := range Governorates() {
		z, ok := byGov[g]
		if !ok {
			z = Zone{Governorate: g}
		}
		out = append(out, z)
	}
	return out, nil
}

func (s *shippingService) UpdateZone(claims *jwtadapter.AccessClaims, z *Zone) (*Zone, error) {
	if claims == nil || !claims.Role.IsAdmin() {
		return nil, errs.ErrForbidden
	}
	if !z.Governorate.IsValid() {
		return nil, errs.ErrDocumentNotFound
	}
	if err := s.sanitizer.SanitizeStruct(z); err != nil {
		return nil, errs.ErrSanitizer
	}
	if err := s.validator.Validate(z); err != nil {
		return nil, err
	}
	z.UpdatedAt = time.Now()
	return s.repo.UpsertShippingZone(z)
}

func (s *shippingService) GetDeliveryZones() ([]Zone, error) {
	all, err := s.allZones()
	if err != nil {
		return nil, err
	}
	out := make([]Zone, 0, len(all))
	for _, z := range all {
		if z.Enabled {
			out = append(out, z)
		}
	}
	return out, nil
}

func (s *shippingService) PickupAvailable() bool {
	st, err := s.settings.GetStoreSettings(nil)
	if err != nil {
		logger.FromCtx(context.Background()).Error("loading the store settings", zap.Error(err))
		return false
	}
	return st.PickupAvailable()
}

func (s *shippingService) Quote(method Method, gov Governorate) (*Quote, error) {
	switch method {
	case Pickup:
		if !s.PickupAvailable() {
			return nil, ErrPickupUnavailable
		}
		return &Quote{Method: Pickup}, nil
	case Delivery:
		if !gov.IsValid() {
			return nil, ErrNotDeliverable
		}
		z, err := s.repo.GetShippingZone(gov)
		if errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, ErrNotDeliverable
		}
		if err != nil {
			return nil, err
		}
		if !z.Enabled {
			return nil, ErrNotDeliverable
		}
		return &Quote{Method: Delivery, Governorate: gov, Fee: z.Fee, EstimatedDays: z.EstimatedDays}, nil
	default:
		return nil, ErrInvalidMethod
	}
}
