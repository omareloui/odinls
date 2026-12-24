package cart

import jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"

// CartService manages the signed-in user's own cart; every method acts on
// claims.ID's cart and needs claims.
type CartService interface {
	// GetMyCart returns the cart, empty when there's none yet.
	GetMyCart(claims *jwtadapter.AccessClaims) (*Cart, error)
	// GetMyCartView returns the cart priced against the current catalog.
	GetMyCartView(claims *jwtadapter.AccessClaims) (*View, error)
	// AddItem adds qty units of a variant (to its line if it's already in
	// the cart). The variant must be orderable.
	AddItem(claims *jwtadapter.AccessClaims, variantID string, qty int) (*Cart, error)
	// UpdateQty sets a line's quantity; 0 removes it.
	UpdateQty(claims *jwtadapter.AccessClaims, variantID string, qty int) (*Cart, error)
	RemoveItem(claims *jwtadapter.AccessClaims, variantID string) (*Cart, error)
	// Clear empties the cart.
	Clear(claims *jwtadapter.AccessClaims) error
}
