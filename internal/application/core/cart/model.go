// Package cart holds the signed-in customer's shopping cart: one per user,
// listing variants and quantities. Prices are never stored; they're resolved
// from the current catalog whenever the cart is shown or checked out.
package cart

import (
	"time"

	"github.com/omareloui/odinls/internal/application/core/product"
)

const (
	// MaxLines caps how many different variants a cart holds.
	MaxLines = 30
	// MaxQty caps one line's quantity.
	MaxQty = 20
)

type Cart struct {
	ID     string `json:"id" bson:"_id,omitempty"`
	UserID string `json:"user_id" bson:"user_id"`
	Items  []Item `json:"items" bson:"items"`

	UpdatedAt time.Time `json:"updated_at" bson:"updated_at"`
}

type Item struct {
	VariantID string `json:"variant_id" bson:"variant_id"`
	// Personalization maps the product's personalization field keys to
	// what the customer filled in. The same variant personalized
	// differently makes separate lines.
	Personalization map[string]string `json:"personalization,omitzero" bson:"personalization,omitempty"`
	Quantity        int               `json:"quantity" bson:"quantity"`
	AddedAt         time.Time         `json:"added_at" bson:"added_at"`
}

// LineKey identifies a cart line: a variant and its personalization.
func LineKey(variantID string, personalization map[string]string) string {
	if k := product.PersonalizationKey(personalization); k != "" {
		return variantID + "-" + k
	}
	return variantID
}

// Key is the item's line key (see LineKey).
func (it Item) Key() string {
	return LineKey(it.VariantID, it.Personalization)
}

// Count is the number of units in the cart.
func (c *Cart) Count() int {
	n := 0
	for _, it := range c.Items {
		n += it.Quantity
	}
	return n
}

// LineRequests is the cart as product line requests.
func (c *Cart) LineRequests() []product.LineRequest {
	out := make([]product.LineRequest, 0, len(c.Items))
	for _, it := range c.Items {
		out = append(out, product.LineRequest{
			Key:             it.Key(),
			VariantID:       it.VariantID,
			Quantity:        it.Quantity,
			Personalization: it.Personalization,
		})
	}
	return out
}

func (c *Cart) indexOf(key string) int {
	for i, it := range c.Items {
		if it.Key() == key {
			return i
		}
	}
	return -1
}

// View is a cart priced against the current catalog.
type View struct {
	Lines    []product.CheckoutLine
	Subtotal float64
	// Count is the number of units.
	Count int
}

// HasIssues reports whether any line can't be ordered as is.
func (v *View) HasIssues() bool {
	for _, l := range v.Lines {
		if !l.OK() {
			return true
		}
	}
	return false
}

func (v *View) IsEmpty() bool {
	return len(v.Lines) == 0
}

// Wholesale reports whether any line is priced wholesale.
func (v *View) Wholesale() bool {
	for _, l := range v.Lines {
		if l.Wholesale {
			return true
		}
	}
	return false
}

// NewView totals lines into a View. Lines with issues don't count towards
// the subtotal.
func NewView(lines []product.CheckoutLine) *View {
	v := &View{Lines: lines}
	for _, l := range lines {
		v.Count += l.Quantity
		if l.OK() {
			v.Subtotal += l.Total()
		}
	}
	return v
}
