package cart

import "context"

import jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"

// CartService manages the signed-in user's own cart; every method acts on
// claims.ID's cart and needs claims.
type CartService interface {
	// GetMyCart returns the cart, empty when there's none yet.
	GetMyCart(ctx context.Context, claims *jwtadapter.AccessClaims) (*Cart, error)
	// GetMyCartView returns the cart priced against the current catalog.
	GetMyCartView(ctx context.Context, claims *jwtadapter.AccessClaims) (*View, error)
	// AddItem adds qty units of a variant, personalized as given (to the
	// line with the same variant and personalization if there's one). The
	// variant must be orderable and the personalization must fit the
	// product's fields (else a *product.PersonalizationError).
	AddItem(ctx context.Context, claims *jwtadapter.AccessClaims, variantID string, qty int, personalization map[string]string) (*Cart, error)
	// UpdateQty sets the quantity of the line with key (see LineKey); 0
	// removes it.
	UpdateQty(ctx context.Context, claims *jwtadapter.AccessClaims, key string, qty int) (*Cart, error)
	// RemoveItem removes the line with key.
	RemoveItem(ctx context.Context, claims *jwtadapter.AccessClaims, key string) (*Cart, error)
	// Clear empties the cart.
	Clear(ctx context.Context, claims *jwtadapter.AccessClaims) error
}
