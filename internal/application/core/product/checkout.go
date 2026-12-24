package product

import (
	"context"
	"errors"
	"fmt"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
)

// ErrOutOfStock is returned when an in-stock variant doesn't have enough
// units left.
var ErrOutOfStock = errors.New("not enough stock")

// LineRequest asks for Quantity units of a variant (e.g. a cart line).
type LineRequest struct {
	VariantID string
	Quantity  int
	// Personalization maps field keys to what the customer filled in.
	Personalization map[string]string
	// Key identifies the line to the caller (e.g. a cart line); it's
	// copied to the CheckoutLine.
	Key string
}

// LineIssue is why a line can't be ordered as is.
type LineIssue string

const (
	// LineGone: the product or variant no longer exists or isn't published.
	LineGone LineIssue = "GONE"
	// LineSoldOut: an in-stock variant with no units left.
	LineSoldOut LineIssue = "SOLD_OUT"
	// LineLowStock: fewer units left than requested (see MaxQty).
	LineLowStock LineIssue = "LOW_STOCK"
	// LinePersonalization: the personalization no longer fits the
	// product's fields (see IssueDetail).
	LinePersonalization LineIssue = "PERSONALIZATION"
)

func (i LineIssue) View() string {
	return map[LineIssue]string{
		LineGone:            "No longer available",
		LineSoldOut:         "Sold out",
		LineLowStock:        "Not enough left in stock",
		LinePersonalization: "Personalization needs updating",
	}[i]
}

// CheckoutLine is a requested variant resolved against the current catalog,
// priced for the viewer. It carries what an order snapshot needs, so it's
// for the cart, checkout and order placement only: show customers no more
// than a PublicProduct would.
type CheckoutLine struct {
	// Key is the request's Key.
	Key       string
	VariantID string
	Quantity  int

	ProductID   string
	ProductSlug string
	ProductName string
	Category    CategoryEnum
	VariantName string
	SKU         string
	Options     map[string]string

	// UnitPrice is what the viewer pays: retail, or wholesale for
	// wholesale clients, plus the personalization surcharge.
	UnitPrice float64
	Wholesale bool
	// DepositPercent is the product's deposit, at least the store's
	// minimum for custom work when the line is personalized.
	DepositPercent float64

	// Personalization is what the customer filled in, in field order.
	Personalization []PersonalizationValue
	// Surcharge is the personalization's part of UnitPrice.
	Surcharge float64

	StockMode StockModeEnum
	// MaxQty is how many units can be ordered; 0 means no limit (made to
	// order).
	MaxQty       int
	LeadTimeDays int
	// TimeToCraft is for the order snapshot; never show it.
	TimeToCraft time.Duration

	Image Image

	// Issue is set when the line can't be ordered as requested.
	Issue LineIssue
	// IssueDetail explains a LinePersonalization issue.
	IssueDetail string
}

// Personalized reports whether the line carries a personalization.
func (l CheckoutLine) Personalized() bool {
	return len(l.Personalization) > 0
}

// Total is the line's price.
func (l CheckoutLine) Total() float64 {
	return l.UnitPrice * float64(l.Quantity)
}

// OK reports whether the line can be ordered as requested.
func (l CheckoutLine) OK() bool {
	return l.Issue == ""
}

func (s *productService) ResolveLines(ctx context.Context, claims *jwtadapter.AccessClaims, reqs []LineRequest) ([]CheckoutLine, error) {
	if len(reqs) == 0 {
		return []CheckoutLine{}, nil
	}

	ids := make([]string, 0, len(reqs))
	for _, r := range reqs {
		ids = append(ids, r.VariantID)
	}
	prods, err := s.repo.GetProductsByVariantIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	byVariant := map[string]*Product{}
	for i := range prods {
		for _, v := range prods[i].Variants {
			byVariant[v.ID] = &prods[i]
		}
	}

	wholesale := s.isWholesale(ctx, claims)
	out := make([]CheckoutLine, 0, len(reqs))
	for _, r := range reqs {
		out = append(out, resolveLine(byVariant[r.VariantID], r, wholesale, s.customMinDeposit))
	}
	return out, nil
}

func resolveLine(p *Product, r LineRequest, wholesale bool, customMinDeposit float64) CheckoutLine {
	line := CheckoutLine{Key: r.Key, VariantID: r.VariantID, Quantity: r.Quantity}
	if p == nil {
		line.Issue = LineGone
		return line
	}
	v, ok := p.VariantByID(r.VariantID)
	if !ok {
		line.Issue = LineGone
		return line
	}
	v.ProductSKU = p.SKU()

	price := v.Price
	if wholesale && v.WholesalePrice > 0 {
		price = v.WholesalePrice
		line.Wholesale = true
	}

	line.ProductID = p.ID
	line.ProductSlug = p.Slug
	line.ProductName = p.Name
	line.Category = p.Category
	line.VariantName = v.Name
	line.SKU = v.SKU()
	line.Options = v.Options
	line.UnitPrice = price
	line.DepositPercent = p.DepositPercent
	line.StockMode = v.StockMode
	line.LeadTimeDays = leadTimeDays(v)
	line.TimeToCraft = v.TimeToCraft
	if imgs := v.EffectiveImages(p); len(imgs) > 0 {
		line.Image = imgs[0]
	}

	values, perr := p.ResolvePersonalization(r.Personalization)
	if perr == nil && len(values) > 0 {
		line.Personalization = values
		line.Surcharge = PersonalizationSurcharge(values)
		line.UnitPrice += line.Surcharge
		line.DepositPercent = max(line.DepositPercent, customMinDeposit)
	}

	switch {
	case !p.Published || v.Hidden:
		line.Issue = LineGone
	case perr != nil:
		line.Issue = LinePersonalization
		line.IssueDetail = perr.Error()
	case v.StockMode == InStock:
		line.MaxQty = max(v.StockQty, 0)
		if v.StockQty <= 0 {
			line.Issue = LineSoldOut
		} else if r.Quantity > v.StockQty {
			line.Issue = LineLowStock
		}
	}
	return line
}

func (s *productService) ReserveStock(ctx context.Context, lines []CheckoutLine) error {
	// One transaction: a line short of stock rolls the others back.
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		for _, l := range lines {
			if l.StockMode != InStock || l.Quantity <= 0 {
				continue
			}
			if err := s.repo.DecrementVariantStock(ctx, l.VariantID, l.Quantity); err != nil {
				if errors.Is(err, ErrOutOfStock) {
					return fmt.Errorf("variant %q: %w", l.VariantID, ErrOutOfStock)
				}
				return err
			}
		}
		return nil
	})
}

func (s *productService) ReleaseStock(ctx context.Context, lines []CheckoutLine) error {
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		for _, l := range lines {
			if l.StockMode != InStock || l.Quantity <= 0 {
				continue
			}
			if err := s.repo.IncrementVariantStock(ctx, l.VariantID, l.Quantity); err != nil {
				return fmt.Errorf("restoring stock of variant %q: %w", l.VariantID, err)
			}
		}
		return nil
	})
}
