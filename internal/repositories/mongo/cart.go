package mongo

import (
	"context"

	"github.com/omareloui/odinls/internal/application/core/cart"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

func (r *repository) GetCartByUserID(ctx context.Context, userID string) (*cart.Cart, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return GetOne[cart.Cart](ctx, r.cartsColl, bson.M{"user_id": userID})
}

func (r *repository) SaveCart(ctx context.Context, c *cart.Cart) (*cart.Cart, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	_, err := r.cartsColl.UpdateOne(ctx,
		bson.M{"user_id": c.UserID},
		bson.M{"$set": bson.M{"items": c.Items, "updated_at": c.UpdatedAt}},
		options.Update().SetUpsert(true))
	if err != nil {
		return nil, err
	}
	return GetOne[cart.Cart](ctx, r.cartsColl, bson.M{"user_id": c.UserID})
}

func (r *repository) DeleteCartByUserID(ctx context.Context, userID string) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	_, err := r.cartsColl.DeleteOne(ctx, bson.M{"user_id": userID})
	return err
}
