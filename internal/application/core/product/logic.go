package product

import (
	"slices"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/counter"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

type productService struct {
	repo           ProductRepository
	validator      interfaces.Validator
	sanitizer      interfaces.Sanitizer
	counterService counter.CounterService
}

func NewProductService(repo ProductRepository, validator interfaces.Validator, sanitizer interfaces.Sanitizer, counterService counter.CounterService) *productService {
	return &productService{
		repo:           repo,
		validator:      validator,
		sanitizer:      sanitizer,
		counterService: counterService,
	}
}

// canRead reports whether the claims can view staff product data (costs,
// materials, wholesale prices).
func canRead(claims *jwtadapter.AccessClaims) bool {
	return claims != nil && claims.IsStaff()
}

// canWrite reports whether the claims can create or update products: admins
// and craftsmen.
func canWrite(claims *jwtadapter.AccessClaims) bool {
	return claims != nil && (claims.Role.IsAdmin() || claims.IsCraftsman())
}

func (s *productService) GetProducts(claims *jwtadapter.AccessClaims, options ...RetrieveOptsFunc) ([]Product, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetProducts(options...)
}

func (s *productService) GetProductByID(claims *jwtadapter.AccessClaims, id string, options ...RetrieveOptsFunc) (*Product, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetProductByID(id, options...)
}

func (s *productService) GetProductByVariantID(claims *jwtadapter.AccessClaims, id string, options ...RetrieveOptsFunc) (*Product, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetProductByVariantID(id, options...)
}

func (s *productService) CreateProduct(claims *jwtadapter.AccessClaims, prod *Product, options ...RetrieveOptsFunc) (*Product, error) {
	if !canWrite(claims) {
		return nil, errs.ErrForbidden
	}

	err := s.sanitizer.SanitizeStruct(prod)
	if err != nil {
		return nil, errs.ErrSanitizer
	}

	if err := s.validator.Validate(prod); err != nil {
		return nil, err
	}

	num, err := s.counterService.AddOneToProduct(claims, prod.Category.Code())
	if err != nil {
		return nil, err
	}

	prod.Number = num

	fillVariantsDefaults(prod)

	return s.repo.CreateProduct(prod, options...)
}

func (s *productService) UpdateProductByID(claims *jwtadapter.AccessClaims, id string, uprod *Product, options ...RetrieveOptsFunc) (*Product, error) {
	if !canWrite(claims) {
		return nil, errs.ErrForbidden
	}

	err := s.sanitizer.SanitizeStruct(uprod)
	if err != nil {
		return nil, errs.ErrSanitizer
	}

	if err := s.validator.Validate(uprod); err != nil {
		return nil, err
	}

	prod, err := s.repo.GetProductByID(id)
	if err != nil {
		return nil, err
	}

	if prod.Category != uprod.Category {
		newnum, err := s.counterService.AddOneToProduct(claims, uprod.Category.Code())
		if err != nil {
			return nil, err
		}
		uprod.Number = newnum
	} else {
		uprod.Number = prod.Number
	}

	uprod.ID = id
	uprod.CreatedAt = prod.CreatedAt

	fillVariantsDefaults(uprod)

	// This keeps the variant even if the new update data doesn't
	// include the same variant.
	for _, variant := range prod.Variants {
		idx := slices.IndexFunc(uprod.Variants, func(uvariant Variant) bool {
			return variant.ID == uvariant.ID
		})
		if idx == -1 {
			uprod.Variants = append(uprod.Variants, variant)
		}
	}

	return s.repo.UpdateProductByID(id, uprod, options...)
}

// fillVariantsDefaults sets each variant's product SKU and, when a price is
// left empty, its estimated price.
func fillVariantsDefaults(prod *Product) {
	for i := range prod.Variants {
		v := &prod.Variants[i]
		v.ProductSKU = prod.SKU()
		if v.Price == 0 {
			// TODO: populate the used materials to set the price
			v.Price = v.EstPrice()
		}
		if v.WholesalePrice == 0 {
			// TODO: populate the used materials to set the price
			v.WholesalePrice = v.EstWholesalePrice()
		}
	}
}
