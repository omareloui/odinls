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
	GetStoreSettings(ctx context.Context, claims *jwtadapter.AccessClaims) (*settings.StoreSettings, error)
}

type shippingService struct {
	repo      ShippingRepository
	tx        interfaces.Transactor
	settings  StoreSettingsReader
	validator interfaces.Validator
	sanitizer interfaces.Sanitizer
}

func NewShippingService(repo ShippingRepository, tx interfaces.Transactor, st StoreSettingsReader, validator interfaces.Validator, sanitizer interfaces.Sanitizer) *shippingService {
	return &shippingService{repo: repo, tx: interfaces.OrNoTx(tx), settings: st, validator: validator, sanitizer: sanitizer}
}

func (s *shippingService) GetZones(ctx context.Context, claims *jwtadapter.AccessClaims) ([]Zone, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}
	return s.allZones(ctx)
}

func (s *shippingService) allZones(ctx context.Context) ([]Zone, error) {
	saved, err := s.repo.GetShippingZones(ctx)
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

func (s *shippingService) UpdateZone(ctx context.Context, claims *jwtadapter.AccessClaims, z *Zone) (*Zone, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Zone, error) {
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
		return s.repo.UpsertShippingZone(ctx, z)
	})
}

func (s *shippingService) GetDeliveryZones(ctx context.Context) ([]Zone, error) {
	all, err := s.allZones(ctx)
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

func (s *shippingService) PickupAvailable(ctx context.Context) bool {
	st, err := s.settings.GetStoreSettings(ctx, nil)
	if err != nil {
		logger.FromCtx(ctx).Error("loading the store settings", zap.Error(err))
		return false
	}
	return st.PickupAvailable()
}

func (s *shippingService) Quote(ctx context.Context, method Method, gov Governorate) (*Quote, error) {
	switch method {
	case Pickup:
		if !s.PickupAvailable(ctx) {
			return nil, ErrPickupUnavailable
		}
		return &Quote{Method: Pickup}, nil
	case Delivery:
		if !gov.IsValid() {
			return nil, ErrNotDeliverable
		}
		z, err := s.repo.GetShippingZone(ctx, gov)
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
