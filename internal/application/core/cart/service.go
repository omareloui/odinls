package cart

import jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"

// CartService manages the signed-in user's own cart; every method acts on
// claims.ID's cart and needs claims.
type CartService interface {
	// GetMyCart returns the cart, empty when there's none yet.
	GetMyCart(claims *jwtadapter.AccessClaims) (*Cart, error)
	// GetMyCartView returns the cart priced against the current catalog.
	GetMyCartView(claims *jwtadapter.AccessClaims) (*View, error)
	// AddItem adds qty units of a variant, personalized as given (to the
	// line with the same variant and personalization if there's one). The
	// variant must be orderable and the personalization must fit the
	// product's fields (else a *product.PersonalizationError).
	AddItem(claims *jwtadapter.AccessClaims, variantID string, qty int, personalization map[string]string) (*Cart, error)
	// UpdateQty sets the quantity of the line with key (see LineKey); 0
	// removes it.
	UpdateQty(claims *jwtadapter.AccessClaims, key string, qty int) (*Cart, error)
	// RemoveItem removes the line with key.
	RemoveItem(claims *jwtadapter.AccessClaims, key string) (*Cart, error)
	// Clear empties the cart.
	Clear(claims *jwtadapter.AccessClaims) error
}
