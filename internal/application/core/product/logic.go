package product

import (
	"context"
	"slices"

	"github.com/omareloui/formmap"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/counter"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

type productService struct {
	repo           ProductRepository
	tx             interfaces.Transactor
	validator      interfaces.Validator
	sanitizer      interfaces.Sanitizer
	counterService counter.CounterService
	storage        interfaces.Storage
	imageProcessor interfaces.ImageProcessor
	clients        ClientLookup

	// customMinDeposit is the least deposit percent of a personalized
	// piece.
	customMinDeposit float64
}

// ServiceOption configures the product service.
type ServiceOption func(*productService)

// WithCustomMinDeposit sets the least deposit percent personalized pieces
// ask for (DefaultCustomMinDepositPercent by default).
func WithCustomMinDeposit(percent float64) ServiceOption {
	return func(s *productService) {
		if percent > 0 && percent <= 100 {
			s.customMinDeposit = percent
		}
	}
}

func NewProductService(
	repo ProductRepository,
	tx interfaces.Transactor,
	validator interfaces.Validator,
	sanitizer interfaces.Sanitizer,
	counterService counter.CounterService,
	storage interfaces.Storage,
	imageProcessor interfaces.ImageProcessor,
	clients ClientLookup,
	opts ...ServiceOption,
) *productService {
	s := &productService{
		repo:           repo,
		tx:             interfaces.OrNoTx(tx),
		validator:      validator,
		sanitizer:      sanitizer,
		counterService: counterService,
		storage:        storage,
		imageProcessor: imageProcessor,
		clients:        clients,

		customMinDeposit: DefaultCustomMinDepositPercent,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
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

func (s *productService) GetProducts(ctx context.Context, claims *jwtadapter.AccessClaims, options ...RetrieveOptsFunc) ([]Product, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetProducts(ctx, options...)
}

func (s *productService) GetProductByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, options ...RetrieveOptsFunc) (*Product, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetProductByID(ctx, id, options...)
}

func (s *productService) GetProductByVariantID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, options ...RetrieveOptsFunc) (*Product, error) {
	if !canRead(claims) {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetProductByVariantID(ctx, id, options...)
}

func (s *productService) CreateProduct(ctx context.Context, claims *jwtadapter.AccessClaims, prod *Product, options ...RetrieveOptsFunc) (*Product, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Product, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		err := s.sanitizer.SanitizeStruct(prod)
		if err != nil {
			return nil, errs.ErrSanitizer
		}

		prod.Slug = normalizeSlug(prod.Slug, prod.Name)

		if err := s.validate(prod); err != nil {
			return nil, err
		}

		prod.Slug, err = uniqueSlug(prod.Slug, func(c string) (bool, error) { return s.repo.SlugTaken(ctx, c, "") })
		if err != nil {
			return nil, err
		}

		num, err := s.counterService.AddOneToProduct(ctx, claims, prod.Category.Code())
		if err != nil {
			return nil, err
		}

		prod.Number = num
		prod.SlugHistory = nil
		prod.Images = nil

		fillVariantsDefaults(prod)

		return s.repo.CreateProduct(ctx, prod, options...)
	})
}

func (s *productService) UpdateProductByID(ctx context.Context, claims *jwtadapter.AccessClaims, id string, uprod *Product, options ...RetrieveOptsFunc) (*Product, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Product, error) {
		if !canWrite(claims) {
			return nil, errs.ErrForbidden
		}

		err := s.sanitizer.SanitizeStruct(uprod)
		if err != nil {
			return nil, errs.ErrSanitizer
		}

		prod, err := s.repo.GetProductByID(ctx, id)
		if err != nil {
			return nil, err
		}

		// An empty slug keeps the current one rather than regenerating it, so
		// links don't change on every save.
		if uprod.Slug == "" {
			uprod.Slug = prod.Slug
		}
		uprod.Slug = normalizeSlug(uprod.Slug, uprod.Name)

		if err := s.validate(uprod); err != nil {
			return nil, err
		}

		if uprod.Slug != prod.Slug {
			uprod.Slug, err = uniqueSlug(uprod.Slug, func(c string) (bool, error) { return s.repo.SlugTaken(ctx, c, id) })
			if err != nil {
				return nil, err
			}
		}
		uprod.SlugHistory = nextSlugHistory(prod.SlugHistory, prod.Slug, uprod.Slug)

		if prod.Category != uprod.Category {
			newnum, err := s.counterService.AddOneToProduct(ctx, claims, uprod.Category.Code())
			if err != nil {
				return nil, err
			}
			uprod.Number = newnum
		} else {
			uprod.Number = prod.Number
		}

		uprod.ID = id
		uprod.CreatedAt = prod.CreatedAt
		// Images are managed by the image methods; the form never carries them.
		uprod.Images = prod.Images
		for i := range uprod.Variants {
			if v, ok := prod.VariantByID(uprod.Variants[i].ID); ok {
				uprod.Variants[i].Images = v.Images
			}
		}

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

		return s.repo.UpdateProductByID(ctx, id, uprod, options...)
	})
}

// validate normalizes the product's personalization fields and validates
// the product.
func (s *productService) validate(prod *Product) error {
	verr := &formmap.ValidationError{Errors: formmap.Errors{}}
	prod.Personalization = normalizePersonalization(prod.Personalization, verr)
	if err := s.validator.Validate(prod); err != nil {
		for k, v := range err.Errors {
			if _, ok := verr.Errors[k]; !ok {
				verr.Errors[k] = v
			}
		}
	}
	if !verr.IsEmpty() {
		return verr
	}
	return nil
}

// normalizeSlug slugifies slug, falling back to the name, then to "product"
// when neither has any ASCII letters or digits.
func normalizeSlug(slug, name string) string {
	if s := Slugify(slug); s != "" {
		return s
	}
	if s := Slugify(name); s != "" {
		return s
	}
	return "product"
}

// nextSlugHistory returns history after a slug change from oldSlug to
// newSlug: the old slug is kept (so its links still resolve) and the new one
// is dropped (it's current again).
func nextSlugHistory(history []string, oldSlug, newSlug string) []string {
	if oldSlug == newSlug {
		return history
	}
	out := slices.DeleteFunc(slices.Clone(history), func(s string) bool { return s == newSlug })
	if oldSlug != "" && !slices.Contains(out, oldSlug) {
		out = append(out, oldSlug)
	}
	return out
}

// fillVariantsDefaults sets each variant's product SKU, stock mode and, when
// a price is left empty, its estimated price.
func fillVariantsDefaults(prod *Product) {
	for i := range prod.Variants {
		v := &prod.Variants[i]
		v.ProductSKU = prod.SKU()
		if v.StockMode == "" {
			v.StockMode = MadeToOrder
		}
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
