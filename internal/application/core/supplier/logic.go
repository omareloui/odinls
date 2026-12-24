package supplier

import (
	"context"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

type supplierService struct {
	repo      SupplierRepository
	tx        interfaces.Transactor
	validator interfaces.Validator
	sanitizer interfaces.Sanitizer
}

func NewSupplierService(supplierRepository SupplierRepository, tx interfaces.Transactor, validator interfaces.Validator, sanitizer interfaces.Sanitizer) *supplierService {
	return &supplierService{
		repo:      supplierRepository,
		tx:        interfaces.OrNoTx(tx),
		validator: validator,
		sanitizer: sanitizer,
	}
}

func (s *supplierService) GetSuppliers(ctx context.Context, claims *jwtadapter.AccessClaims) ([]Supplier, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}

	sup, err := s.repo.GetSuppliers(ctx)
	return sup, err
}

func (s *supplierService) GetSupplierByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string) (*Supplier, error) {
	if claims == nil || !claims.IsStaff() {
		return nil, errs.ErrForbidden
	}

	return s.repo.GetSupplierByID(ctx, id)
}

func (s *supplierService) CreateSupplier(ctx context.Context, claims *jwtadapter.AccessClaims, sup *Supplier) (*Supplier, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Supplier, error) {
		if claims == nil || !claims.Role.IsAdmin() {
			return nil, errs.ErrForbidden
		}

		if err := s.sanitizer.SanitizeStruct(sup); err != nil {
			return nil, err
		}

		if err := s.validator.Validate(sup); err != nil {
			return nil, err
		}

		return s.repo.CreateSupplier(ctx, sup)
	})
}

func (s *supplierService) UpdateSupplierByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, sup *Supplier) (*Supplier, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Supplier, error) {
		if claims == nil || !claims.Role.IsAdmin() {
			return nil, errs.ErrForbidden
		}

		if err := s.sanitizer.SanitizeStruct(sup); err != nil {
			return nil, err
		}

		if err := s.validator.Validate(sup); err != nil {
			return nil, err
		}

		return s.repo.UpdateSupplierByID(ctx, id, sup)
	})
}
