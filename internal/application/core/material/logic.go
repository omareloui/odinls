package material

import (
	"context"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

type materialService struct {
	repo      MaterialRepository
	tx        interfaces.Transactor
	validator interfaces.Validator
	sanitizer interfaces.Sanitizer
}

func NewMaterialService(repo MaterialRepository, tx interfaces.Transactor, validator interfaces.Validator, sanitizer interfaces.Sanitizer) *materialService {
	return &materialService{
		repo:      repo,
		tx:        interfaces.OrNoTx(tx),
		validator: validator,
		sanitizer: sanitizer,
	}
}

func (s *materialService) GetMaterials(ctx context.Context, claims *jwtadapter.AccessClaims, options ...RetrieveOptsFunc) ([]Material, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}

	return s.repo.GetMaterials(ctx, options...)
}

func (s *materialService) GetMaterialByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, options ...RetrieveOptsFunc) (*Material, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}

	return s.repo.GetMaterialByID(ctx, id, options...)
}

func (s *materialService) CreateMaterial(ctx context.Context, claims *jwtadapter.AccessClaims, mat *Material, options ...RetrieveOptsFunc) (*Material, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Material, error) {
		if claims == nil || !claims.Role.IsAdmin() {
			return nil, errs.ErrForbidden
		}

		err := s.sanitizer.SanitizeStruct(mat)
		if err != nil {
			return nil, errs.ErrSanitizer
		}

		if err := s.validator.Validate(mat); err != nil {
			return nil, err
		}

		return s.repo.CreateMaterial(ctx, mat, options...)
	})
}

func (s *materialService) UpdateMaterialByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, umat *Material, options ...RetrieveOptsFunc) (*Material, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Material, error) {
		if claims == nil || !claims.Role.IsAdmin() {
			return nil, errs.ErrForbidden
		}

		err := s.sanitizer.SanitizeStruct(umat)
		if err != nil {
			return nil, errs.ErrSanitizer
		}

		if err := s.validator.Validate(umat); err != nil {
			return nil, err
		}

		return s.repo.UpdateMaterialByID(ctx, id, umat, options...)
	})
}
