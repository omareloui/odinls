package cart

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

var (
	ErrInvalidQty   = errors.New("invalid quantity")
	ErrCartFull     = errors.New("the cart is full")
	ErrUnavailable  = errors.New("this piece can't be ordered right now")
	ErrSoldOut      = errors.New("sold out")
	ErrNotEnoughQty = errors.New("not enough left in stock")
	// ErrTooLong is a personalization value over the length any field
	// accepts.
	ErrTooLong = errors.New("personalization too long")
)

// maxValueLen caps a personalization value before it reaches the catalog
// check, so carts never store huge strings.
const maxValueLen = product.MaxPersonalizationMaxLen

// LineResolver prices variants for the viewer. product.ProductService
// implements it.
type LineResolver interface {
	ResolveLines(ctx context.Context, claims *jwtadapter.AccessClaims, reqs []product.LineRequest) ([]product.CheckoutLine, error)
}

type cartService struct {
	repo     CartRepository
	tx       interfaces.Transactor
	products LineResolver
	now      func() time.Time
}

func NewCartService(repo CartRepository, tx interfaces.Transactor, products LineResolver) *cartService {
	return &cartService{repo: repo, tx: interfaces.OrNoTx(tx), products: products, now: time.Now}
}

func (s *cartService) GetMyCart(ctx context.Context, claims *jwtadapter.AccessClaims) (*Cart, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	c, err := s.repo.GetCartByUserID(ctx, claims.ID)
	if errors.Is(err, errs.ErrDocumentNotFound) {
		return &Cart{UserID: claims.ID, Items: []Item{}}, nil
	}
	return c, err
}

func (s *cartService) GetMyCartView(ctx context.Context, claims *jwtadapter.AccessClaims) (*View, error) {
	c, err := s.GetMyCart(ctx, claims)
	if err != nil {
		return nil, err
	}
	lines, err := s.products.ResolveLines(ctx, claims, c.LineRequests())
	if err != nil {
		return nil, err
	}
	return NewView(lines), nil
}

func (s *cartService) AddItem(ctx context.Context, claims *jwtadapter.AccessClaims, variantID string, qty int, personalization map[string]string) (*Cart, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Cart, error) {
		if qty < 1 || qty > MaxQty {
			return nil, ErrInvalidQty
		}
		personalization = product.CleanPersonalization(personalization)
		if len(personalization) > product.MaxPersonalizationFields {
			return nil, &product.PersonalizationError{Reason: "too many personalization fields"}
		}
		for _, v := range personalization {
			if utf8.RuneCountInString(v) > maxValueLen {
				return nil, ErrTooLong
			}
		}
		c, err := s.GetMyCart(ctx, claims)
		if err != nil {
			return nil, err
		}

		key := LineKey(variantID, personalization)
		idx := c.indexOf(key)
		if idx == -1 && len(c.Items) >= MaxLines {
			return nil, ErrCartFull
		}
		total := qty
		if idx != -1 {
			total += c.Items[idx].Quantity
		}
		total = min(total, MaxQty)

		if err := s.checkOrderable(ctx, claims, variantID, total, personalization); err != nil {
			return nil, err
		}

		if idx == -1 {
			c.Items = append(c.Items, Item{VariantID: variantID, Personalization: personalization, Quantity: total, AddedAt: s.now()})
		} else {
			c.Items[idx].Quantity = total
		}
		return s.save(ctx, c)
	})
}

func (s *cartService) UpdateQty(ctx context.Context, claims *jwtadapter.AccessClaims, key string, qty int) (*Cart, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Cart, error) {
		if qty == 0 {
			return s.RemoveItem(ctx, claims, key)
		}
		if qty < 0 || qty > MaxQty {
			return nil, ErrInvalidQty
		}
		c, err := s.GetMyCart(ctx, claims)
		if err != nil {
			return nil, err
		}
		idx := c.indexOf(key)
		if idx == -1 {
			return nil, errs.ErrDocumentNotFound
		}
		// Lowering a quantity is always fine (it may fix a stock issue); raising
		// it must fit what's left.
		if qty > c.Items[idx].Quantity {
			it := c.Items[idx]
			if err := s.checkOrderable(ctx, claims, it.VariantID, qty, it.Personalization); err != nil {
				return nil, err
			}
		}
		c.Items[idx].Quantity = qty
		return s.save(ctx, c)
	})
}

func (s *cartService) RemoveItem(ctx context.Context, claims *jwtadapter.AccessClaims, key string) (*Cart, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*Cart, error) {
		c, err := s.GetMyCart(ctx, claims)
		if err != nil {
			return nil, err
		}
		idx := c.indexOf(key)
		if idx == -1 {
			return c, nil
		}
		c.Items = append(c.Items[:idx], c.Items[idx+1:]...)
		return s.save(ctx, c)
	})
}

func (s *cartService) Clear(ctx context.Context, claims *jwtadapter.AccessClaims) error {
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if claims == nil || claims.ID == "" {
			return errs.ErrForbidden
		}
		return s.repo.DeleteCartByUserID(ctx, claims.ID)
	})
}

// checkOrderable makes sure qty units of the variant, personalized as
// given, can be ordered. A personalization that doesn't fit comes back as
// a *product.PersonalizationError.
func (s *cartService) checkOrderable(ctx context.Context, claims *jwtadapter.AccessClaims, variantID string, qty int, personalization map[string]string) error {
	lines, err := s.products.ResolveLines(ctx, claims, []product.LineRequest{{VariantID: variantID, Quantity: qty, Personalization: personalization}})
	if err != nil {
		return err
	}
	if len(lines) != 1 {
		return ErrUnavailable
	}
	switch lines[0].Issue {
	case "":
		return nil
	case product.LineLowStock:
		return ErrNotEnoughQty
	case product.LineSoldOut:
		return ErrSoldOut
	case product.LinePersonalization:
		return &product.PersonalizationError{Reason: lines[0].IssueDetail}
	default:
		return ErrUnavailable
	}
}

func (s *cartService) save(ctx context.Context, c *Cart) (*Cart, error) {
	c.UpdatedAt = s.now()
	if c.Items == nil {
		c.Items = []Item{}
	}
	return s.repo.SaveCart(ctx, c)
}
