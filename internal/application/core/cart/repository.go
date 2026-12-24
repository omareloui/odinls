package cart

type CartRepository interface {
	// GetCartByUserID returns errs.ErrDocumentNotFound when the user has no
	// cart.
	GetCartByUserID(userID string) (*Cart, error)
	// SaveCart upserts the user's cart.
	SaveCart(c *Cart) (*Cart, error)
	DeleteCartByUserID(userID string) error
}
