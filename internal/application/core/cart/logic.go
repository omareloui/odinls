package cart

import (
	"errors"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/product"
	"github.com/omareloui/odinls/internal/errs"
)

var (
	ErrInvalidQty   = errors.New("invalid quantity")
	ErrCartFull     = errors.New("the cart is full")
	ErrUnavailable  = errors.New("this piece can't be ordered right now")
	ErrSoldOut      = errors.New("sold out")
	ErrNotEnoughQty = errors.New("not enough left in stock")
)

// LineResolver prices variants for the viewer. product.ProductService
// implements it.
type LineResolver interface {
	ResolveLines(claims *jwtadapter.AccessClaims, reqs []product.LineRequest) ([]product.CheckoutLine, error)
}

type cartService struct {
	repo     CartRepository
	products LineResolver
	now      func() time.Time
}

func NewCartService(repo CartRepository, products LineResolver) *cartService {
	return &cartService{repo: repo, products: products, now: time.Now}
}

func (s *cartService) GetMyCart(claims *jwtadapter.AccessClaims) (*Cart, error) {
	if claims == nil || claims.ID == "" {
		return nil, errs.ErrForbidden
	}
	c, err := s.repo.GetCartByUserID(claims.ID)
	if errors.Is(err, errs.ErrDocumentNotFound) {
		return &Cart{UserID: claims.ID, Items: []Item{}}, nil
	}
	return c, err
}

func (s *cartService) GetMyCartView(claims *jwtadapter.AccessClaims) (*View, error) {
	c, err := s.GetMyCart(claims)
	if err != nil {
		return nil, err
	}
	lines, err := s.products.ResolveLines(claims, c.LineRequests())
	if err != nil {
		return nil, err
	}
	return NewView(lines), nil
}

func (s *cartService) AddItem(claims *jwtadapter.AccessClaims, variantID string, qty int) (*Cart, error) {
	if qty < 1 || qty > MaxQty {
		return nil, ErrInvalidQty
	}
	c, err := s.GetMyCart(claims)
	if err != nil {
		return nil, err
	}

	idx := c.indexOf(variantID)
	if idx == -1 && len(c.Items) >= MaxLines {
		return nil, ErrCartFull
	}
	total := qty
	if idx != -1 {
		total += c.Items[idx].Quantity
	}
	total = min(total, MaxQty)

	if err := s.checkOrderable(claims, variantID, total); err != nil {
		return nil, err
	}

	if idx == -1 {
		c.Items = append(c.Items, Item{VariantID: variantID, Quantity: total, AddedAt: s.now()})
	} else {
		c.Items[idx].Quantity = total
	}
	return s.save(c)
}

func (s *cartService) UpdateQty(claims *jwtadapter.AccessClaims, variantID string, qty int) (*Cart, error) {
	if qty == 0 {
		return s.RemoveItem(claims, variantID)
	}
	if qty < 0 || qty > MaxQty {
		return nil, ErrInvalidQty
	}
	c, err := s.GetMyCart(claims)
	if err != nil {
		return nil, err
	}
	idx := c.indexOf(variantID)
	if idx == -1 {
		return nil, errs.ErrDocumentNotFound
	}
	// Lowering a quantity is always fine (it may fix a stock issue); raising
	// it must fit what's left.
	if qty > c.Items[idx].Quantity {
		if err := s.checkOrderable(claims, variantID, qty); err != nil {
			return nil, err
		}
	}
	c.Items[idx].Quantity = qty
	return s.save(c)
}

func (s *cartService) RemoveItem(claims *jwtadapter.AccessClaims, variantID string) (*Cart, error) {
	c, err := s.GetMyCart(claims)
	if err != nil {
		return nil, err
	}
	idx := c.indexOf(variantID)
	if idx == -1 {
		return c, nil
	}
	c.Items = append(c.Items[:idx], c.Items[idx+1:]...)
	return s.save(c)
}

func (s *cartService) Clear(claims *jwtadapter.AccessClaims) error {
	if claims == nil || claims.ID == "" {
		return errs.ErrForbidden
	}
	return s.repo.DeleteCartByUserID(claims.ID)
}

// checkOrderable makes sure qty units of the variant can be ordered.
func (s *cartService) checkOrderable(claims *jwtadapter.AccessClaims, variantID string, qty int) error {
	lines, err := s.products.ResolveLines(claims, []product.LineRequest{{VariantID: variantID, Quantity: qty}})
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
	default:
		return ErrUnavailable
	}
}

func (s *cartService) save(c *Cart) (*Cart, error) {
	c.UpdatedAt = s.now()
	if c.Items == nil {
		c.Items = []Item{}
	}
	return s.repo.SaveCart(c)
}
