package cart

import "context"

type CartRepository interface {
	// GetCartByUserID returns errs.ErrDocumentNotFound when the user has no
	// cart.
	GetCartByUserID(ctx context.Context, userID string) (*Cart, error)
	// SaveCart upserts the user's cart.
	SaveCart(ctx context.Context, c *Cart) (*Cart, error)
	DeleteCartByUserID(ctx context.Context, userID string) error
}
