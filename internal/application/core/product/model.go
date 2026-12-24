package product

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/omareloui/odinls/internal/application/core/material"
)

const (
	hourlyRate = 60

	monthlyFixedCosts = 6000
	monthlyWorkHours  = 176
	hourlyFixedCosts  = monthlyFixedCosts / monthlyWorkHours

	incalculableCostsPercentage = 0.05

	retailProfitPercentage    = 1
	wholesaleProfitPercentage = 0.5
)

type Product struct {
	ID     string `json:"id" formfield:"-" bson:"_id,omitempty"`
	Number uint8  `json:"number" formfield:"-" bson:"number,omitempty"`

	Name        string       `json:"name" formfield:"name" bson:"name,omitempty" conform:"trim,title" validate:"required,min=3,max=255"`
	Description string       `json:"description" formfield:"description" bson:"description,omitempty" conform:"trim"`
	Category    CategoryEnum `json:"category" formfield:"category" bson:"category,omitempty" conform:"trim,upper" validate:"required,oneof=UNKNOWN BACK_PACKS BAGS BOOKMARKS BRACELETS CUFFS DESK_PADS FOLDERS HAIR_SLIDERS HAND_BAGS MASKS PHONE_CASES TOOLS WALLETS"`

	// Slug is the product's public URL segment. It's generated from the name
	// when left empty, and is unique across products (including their
	// SlugHistory).
	Slug string `json:"slug" formfield:"slug" bson:"slug,omitempty" conform:"trim,lower" validate:"required,max=120"`
	// SlugHistory holds previous slugs, so old links redirect to the current
	// one.
	SlugHistory []string `json:"slug_history" formfield:"-" bson:"slug_history,omitempty"`

	Published      bool    `json:"published" formfield:"published" bson:"published"`
	Featured       bool    `json:"featured" formfield:"featured" bson:"featured"`
	DepositPercent float64 `json:"deposit_percent" formfield:"deposit_percent" bson:"deposit_percent" validate:"gte=0,lte=100"`

	// Images are managed through the image endpoints, never the product form.
	Images []Image `json:"images" formfield:"-" bson:"images,omitempty"`

	// Personalization lists what customers can personalize (initials, a
	// thread color, ...). A personalized piece always asks for a deposit.
	Personalization []PersonalizationField `json:"personalization" formfield:"-" bson:"personalization" validate:"dive"`

	Variants []Variant `json:"variants" formfield:"variant" bson:"variants" validate:"required,min=1,dive"`

	CreatedAt time.Time `json:"created_at" formfield:"-" bson:"created_at"`
	UpdatedAt time.Time `json:"updated_at" formfield:"-" bson:"updated_at"`
}

func (p *Product) SKU() string {
	return fmt.Sprintf("%s%03d", p.Category.Code(), int(p.Number))
}

type MaterialUsage struct {
	MaterialID string  `json:"material_id" formfield:"material_id" bson:"material_id"`
	Quantity   float64 `json:"quantity" formfield:"quantity" bson:"quantity"`

	Material *material.Material `json:"material" formfield:"-" bson:"populated_material"`
}

type Variant struct {
	ID          string `json:"id" formfield:"-" bson:"_id,omitempty"`
	Suffix      string `json:"suffix" formfield:"variant.suffix" bson:"suffix,omitempty" conform:"trim,lower" validate:"required,min=2,max=255"`
	Name        string `json:"name" formfield:"name" bson:"name,omitempty" conform:"trim,title" validate:"required,min=3,max=255"`
	Description string `json:"description" formfield:"description" conform:"trim" bson:"description,omitempty"`

	// The options that make this variant
	Options map[string]string `json:"options" formfield:"options" bson:"options,omitempty"`

	MaterialUsage []MaterialUsage `json:"material_usage" formfield:"material" bson:"material_usage"`

	Price          float64 `json:"price" formfield:"price" bson:"price"`
	WholesalePrice float64 `json:"wholesale_price" formfield:"wholesale_price" bson:"wholesale_price"`

	TimeToCraft time.Duration `json:"time_to_craft" formfield:"time_to_craft" bson:"time_to_craft,omitempty"`
	ProductSKU  string        `json:"-" formfield:"-" bson:"-"`

	Hidden    bool          `json:"hidden" formfield:"hidden" bson:"hidden"`
	StockMode StockModeEnum `json:"stock_mode" formfield:"stock_mode" bson:"stock_mode,omitempty" validate:"omitempty,oneof=MADE_TO_ORDER IN_STOCK"`
	StockQty  int           `json:"stock_qty" formfield:"stock_qty" bson:"stock_qty" validate:"gte=0"`

	// Images override the product images for this variant when set. Managed
	// through the image endpoints, never the product form.
	Images []Image `json:"images" formfield:"-" bson:"images,omitempty"`
}

// Image is an uploaded product photo, stored in several sizes.
type Image struct {
	// ID is the content hash the stored files are keyed by.
	ID  string `json:"id" bson:"id"`
	Alt string `json:"alt" bson:"alt,omitempty"`
	// Sizes maps a size name (see ImageSizes) to its public URL.
	Sizes map[string]string `json:"sizes" bson:"sizes"`
	Order int               `json:"order" bson:"order"`
}

// URL returns the image's public URL for size, falling back to any other
// stored size.
func (i Image) URL(size string) string {
	if u, ok := i.Sizes[size]; ok {
		return u
	}
	for _, s := range ImageSizes {
		if u, ok := i.Sizes[s.Name]; ok {
			return u
		}
	}
	return ""
}

// CoverImage returns the first product image (by Order), if any.
func (p *Product) CoverImage() (Image, bool) {
	if len(p.Images) == 0 {
		return Image{}, false
	}
	return p.SortedImages()[0], true
}

// SortedImages returns the product images sorted by Order.
func (p *Product) SortedImages() []Image {
	return sortedImages(p.Images)
}

// VariantByID returns the product's variant with id, if any.
func (p *Product) VariantByID(id string) (*Variant, bool) {
	for i := range p.Variants {
		if p.Variants[i].ID == id {
			return &p.Variants[i], true
		}
	}
	return nil, false
}

// EffectiveImages returns the variant's own images when it has any, otherwise
// the product's, sorted by Order.
func (v *Variant) EffectiveImages(p *Product) []Image {
	if len(v.Images) > 0 {
		return sortedImages(v.Images)
	}
	return sortedImages(p.Images)
}

// IsAvailable reports whether the variant can be ordered: it's visible and
// either made to order or has stock left.
func (v *Variant) IsAvailable() bool {
	if v.Hidden {
		return false
	}
	switch v.StockMode {
	case InStock:
		return v.StockQty > 0
	default:
		return true
	}
}

// LeadTime is how long until the variant can ship: zero when it's in stock,
// otherwise its time to craft.
func (v *Variant) LeadTime() time.Duration {
	if v.StockMode == InStock && v.StockQty > 0 {
		return 0
	}
	return v.TimeToCraft
}

func sortedImages(imgs []Image) []Image {
	out := slices.Clone(imgs)
	slices.SortStableFunc(out, func(a, b Image) int { return a.Order - b.Order })
	return out
}

func (v *Variant) SKU() string {
	return fmt.Sprintf("%s-%s", v.ProductSKU, v.Suffix)
}

func (v *Variant) MaterialCost() float64 {
	var sum float64 = 0
	for _, u := range v.MaterialUsage {
		if u.Material == nil {
			return 0
		}
		sum += u.Quantity * u.Material.PricePerUnit
	}
	return sum * (1 + incalculableCostsPercentage)
}

func (v *Variant) TimeCost() float64 {
	return hourlyRate * v.TimeToCraft.Hours()
}

func (v *Variant) FixedCost() float64 {
	return hourlyFixedCosts * v.TimeToCraft.Hours()
}

func (v *Variant) TotalCost() float64 {
	return v.TimeCost() + v.MaterialCost() + v.FixedCost()
}

func (v *Variant) EstPrice() float64 {
	return v.estPrice(retailProfitPercentage)
}

func (v *Variant) EstWholesalePrice() float64 {
	return v.estPrice(wholesaleProfitPercentage)
}

func (v *Variant) estPrice(profitPercentage float64) float64 {
	return math.Floor((v.TotalCost()*(1+profitPercentage))/5) * 5
}

func (v *Variant) Profit(price float64) float64 {
	return price - v.TotalCost()
}

func (v *Variant) MaxDiscountPercentage(price float64) float64 {
	profit := v.Profit(price)
	return profit / price * 100
}
