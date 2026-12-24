package sql

import (
	"context"

	"github.com/omareloui/odinls/internal/application/core/cart"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type cartRow struct {
	UserID    string     `db:"user_id"`
	UpdatedAt sqldb.Time `db:"updated_at"`
}

type cartItemRow struct {
	UserID          string                        `db:"user_id"`
	LineKey         string                        `db:"line_key"`
	VariantID       string                        `db:"variant_id"`
	Personalization sqldb.JSON[map[string]string] `db:"personalization"`
	Quantity        int                           `db:"quantity"`
	AddedAt         sqldb.Time                    `db:"added_at"`
	Position        int                           `db:"position"`
}

// GetCartByUserID returns the user's cart. A cart's ID is its user's.
func (r *repo) GetCartByUserID(ctx context.Context, userID string) (*cart.Cart, error) {
	if err := sqldb.CheckID(userID); err != nil {
		return nil, err
	}
	row, err := sqldb.Get[cartRow](ctx, r.db, `SELECT * FROM carts WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	items, err := sqldb.Select[cartItemRow](ctx, r.db,
		`SELECT * FROM cart_items WHERE user_id = ? ORDER BY position`, userID)
	if err != nil {
		return nil, err
	}

	c := &cart.Cart{
		ID:        row.UserID,
		UserID:    row.UserID,
		Items:     make([]cart.Item, len(items)),
		UpdatedAt: row.UpdatedAt.Time,
	}
	for i, it := range items {
		c.Items[i] = cart.Item{
			VariantID:       it.VariantID,
			Personalization: it.Personalization.V,
			Quantity:        it.Quantity,
			AddedAt:         it.AddedAt.Time,
		}
	}
	return c, nil
}

func (r *repo) SaveCart(ctx context.Context, c *cart.Cart) (*cart.Cart, error) {
	if err := sqldb.CheckID(c.UserID); err != nil {
		return nil, err
	}
	updatedAt := c.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = sqldb.Now()
	}
	items := make([]cartItemRow, len(c.Items))
	for i, it := range c.Items {
		items[i] = cartItemRow{
			LineKey:         it.Key(),
			VariantID:       it.VariantID,
			Personalization: sqldb.NewJSON(it.Personalization),
			Quantity:        it.Quantity,
			AddedAt:         sqldb.T(it.AddedAt),
			Position:        i,
		}
		if items[i].AddedAt.IsZero() {
			items[i].AddedAt = sqldb.T(updatedAt)
		}
	}

	err := r.tx(ctx, func(ctx context.Context) error {
		_, err := sqldb.Exec(ctx, r.db, `INSERT INTO carts (user_id, updated_at) VALUES (?, ?)
			ON CONFLICT (user_id) DO UPDATE SET updated_at = excluded.updated_at`,
			c.UserID, sqldb.T(updatedAt))
		if err != nil {
			return err
		}
		return sqldb.ReplaceChildren(ctx, r.db, "cart_items", "user_id", c.UserID, items)
	})
	if err != nil {
		return nil, err
	}
	return r.GetCartByUserID(ctx, c.UserID)
}

func (r *repo) DeleteCartByUserID(ctx context.Context, userID string) error {
	if err := sqldb.CheckID(userID); err != nil {
		return err
	}
	_, err := sqldb.Exec(ctx, r.db, `DELETE FROM carts WHERE user_id = ?`, userID)
	return err
}
