package product

import (
	"context"
	"errors"
	"math"
	"strings"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/client"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

const (
	// craftHoursPerDay is how many hours of crafting a piece gets per working
	// day, used to turn TimeToCraft into a shipping estimate.
	craftHoursPerDay = 6
	maxQueryLen      = 100
	maxFeatured      = 24
)

// ClientLookup finds the client linked to a user account.
// client.ClientService implements it.
type ClientLookup interface {
	GetClientByUserID(ctx context.Context, claims *jwtadapter.AccessClaims, userID string) (*client.Client, error)
}

// PublicProduct is a product as the storefront shows it: no costs,
// materials, raw craft times, hidden variants or (unless the viewer is a
// wholesale client) wholesale prices.
type PublicProduct struct {
	ID             string
	Slug           string
	Name           string
	Description    string
	Category       CategoryEnum
	Featured       bool
	DepositPercent float64
	Images         []Image
	Variants       []PublicVariant
	// Wholesale reports whether UnitPrice is the wholesale price.
	Wholesale bool

	// Personalization is what the customer can personalize.
	Personalization []PersonalizationField
	// PersonalizedDepositPercent is the deposit a personalized piece asks
	// for (at least the store's minimum for custom work).
	PersonalizedDepositPercent float64
}

// PublicVariant is a visible variant of a PublicProduct.
type PublicVariant struct {
	ID          string
	Name        string
	Description string
	Options     map[string]string
	// UnitPrice is the price the viewer pays: retail, or wholesale for
	// wholesale clients.
	UnitPrice float64
	StockMode StockModeEnum
	// Available reports whether the variant can be ordered.
	Available bool
	// InStock reports whether the variant ships from stock.
	InStock bool
	// MaxQty is how many units are left to order; 0 means no limit (made to
	// order).
	MaxQty int
	// LeadTimeDays estimates the days until a made-to-order piece ships.
	LeadTimeDays int
	// Images are the variant's own images, or the product's.
	Images []Image
}

// CategorySummary is a category that has published products.
type CategorySummary struct {
	Category CategoryEnum
	Count    int
	// Cover is the first image of the category's top product (may be empty).
	Cover Image
}

// CoverImage returns the product's first image, if any.
func (p *PublicProduct) CoverImage() (Image, bool) {
	if len(p.Images) == 0 {
		return Image{}, false
	}
	return p.Images[0], true
}

// VariantByID returns the visible variant with id, if any.
func (p *PublicProduct) VariantByID(id string) (*PublicVariant, bool) {
	for i := range p.Variants {
		if p.Variants[i].ID == id {
			return &p.Variants[i], true
		}
	}
	return nil, false
}

// DefaultVariant is the first available variant, or the first variant.
func (p *PublicProduct) DefaultVariant() *PublicVariant {
	for i := range p.Variants {
		if p.Variants[i].Available {
			return &p.Variants[i]
		}
	}
	if len(p.Variants) == 0 {
		return nil
	}
	return &p.Variants[0]
}

// PriceRange returns the lowest and highest variant prices.
func (p *PublicProduct) PriceRange() (lo, hi float64) {
	for i, v := range p.Variants {
		if i == 0 || v.UnitPrice < lo {
			lo = v.UnitPrice
		}
		if v.UnitPrice > hi {
			hi = v.UnitPrice
		}
	}
	return lo, hi
}

// Available reports whether any variant can be ordered.
func (p *PublicProduct) Available() bool {
	for _, v := range p.Variants {
		if v.Available {
			return true
		}
	}
	return false
}

// toPublic maps a product to what the storefront may see.
func toPublic(p *Product, wholesale bool, customMinDeposit float64) PublicProduct {
	out := PublicProduct{
		Personalization:            p.Personalization,
		PersonalizedDepositPercent: max(p.DepositPercent, customMinDeposit),

		ID:             p.ID,
		Slug:           p.Slug,
		Name:           p.Name,
		Description:    p.Description,
		Category:       p.Category,
		Featured:       p.Featured,
		DepositPercent: p.DepositPercent,
		Images:         p.SortedImages(),
		Variants:       []PublicVariant{},
	}

	for i := range p.Variants {
		v := &p.Variants[i]
		if v.Hidden {
			continue
		}
		price := v.Price
		if wholesale && v.WholesalePrice > 0 {
			price = v.WholesalePrice
			out.Wholesale = true
		}
		out.Variants = append(out.Variants, PublicVariant{
			ID:           v.ID,
			Name:         v.Name,
			Description:  v.Description,
			Options:      v.Options,
			UnitPrice:    price,
			StockMode:    v.StockMode,
			Available:    v.IsAvailable(),
			InStock:      v.StockMode == InStock && v.StockQty > 0,
			MaxQty:       maxQty(v),
			LeadTimeDays: leadTimeDays(v),
			Images:       v.EffectiveImages(p),
		})
	}
	return out
}

func maxQty(v *Variant) int {
	if v.StockMode == InStock {
		return max(v.StockQty, 0)
	}
	return 0
}

func leadTimeDays(v *Variant) int {
	lt := v.LeadTime()
	if lt <= 0 {
		return 0
	}
	return max(1, int(math.Ceil(lt.Hours()/craftHoursPerDay)))
}

// isWholesale reports whether the viewer is a wholesale client. Lookup
// failures fall back to retail prices rather than failing the page.
func (s *productService) isWholesale(ctx context.Context, claims *jwtadapter.AccessClaims) bool {
	if claims == nil || s.clients == nil {
		return false
	}
	cli, err := s.clients.GetClientByUserID(ctx, claims, claims.ID)
	if err != nil {
		if !errors.Is(err, errs.ErrDocumentNotFound) {
			logger.FromCtx(ctx).Warn("looking up the viewer's client",
				zap.String("user", claims.ID), zap.Error(err))
		}
		return false
	}
	return cli.WholesaleAsDefault
}

func (s *productService) GetPublishedProducts(ctx context.Context, claims *jwtadapter.AccessClaims, filter CatalogFilter, page Page) ([]PublicProduct, int, error) {
	filter.Query = strings.TrimSpace(filter.Query)
	if len(filter.Query) > maxQueryLen {
		filter.Query = strings.ToValidUTF8(filter.Query[:maxQueryLen], "")
	}
	if filter.Category != "" && !isCategory(filter.Category) {
		return []PublicProduct{}, 0, nil
	}

	prods, total, err := s.repo.FindPublishedProducts(ctx, filter, page)
	if err != nil {
		return nil, 0, err
	}

	wholesale := s.isWholesale(ctx, claims)
	out := make([]PublicProduct, 0, len(prods))
	for i := range prods {
		out = append(out, toPublic(&prods[i], wholesale, s.customMinDeposit))
	}
	return out, total, nil
}

func (s *productService) GetFeaturedProducts(ctx context.Context, claims *jwtadapter.AccessClaims, limit int) ([]PublicProduct, error) {
	limit = min(max(limit, 1), maxFeatured)
	prods, _, err := s.GetPublishedProducts(ctx, claims, CatalogFilter{FeaturedOnly: true}, Page{Number: 1, Size: limit})
	return prods, err
}

func (s *productService) GetPublishedProductBySlug(ctx context.Context, claims *jwtadapter.AccessClaims, slug string) (*PublicProduct, string, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return nil, "", errs.ErrDocumentNotFound
	}

	prod, err := s.repo.GetPublishedProductBySlug(ctx, slug)
	if err != nil {
		return nil, "", err
	}

	out := toPublic(prod, s.isWholesale(ctx, claims), s.customMinDeposit)
	if len(out.Variants) == 0 {
		return nil, "", errs.ErrDocumentNotFound
	}

	redirect := ""
	if prod.Slug != slug {
		redirect = prod.Slug
	}
	return &out, redirect, nil
}

func (s *productService) GetPublishedCategories(ctx context.Context, _ *jwtadapter.AccessClaims) ([]CategorySummary, error) {
	return s.repo.GetPublishedCategories(ctx)
}

func isCategory(c CategoryEnum) bool {
	for _, known := range CategoriesEnums() {
		if c == known {
			return true
		}
	}
	return false
}
