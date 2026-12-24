package sql

import (
	"context"

	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type tokenRow struct {
	ID        string         `db:"id"`
	UserID    string         `db:"user_id"`
	Kind      user.TokenKind `db:"kind"`
	Hash      string         `db:"hash"`
	Email     string         `db:"email"`
	ExpiresAt sqldb.Time     `db:"expires_at"`
	CreatedAt sqldb.Time     `db:"created_at"`
}

func (row *tokenRow) toDomain() *user.Token {
	return &user.Token{
		ID:        row.ID,
		UserID:    row.UserID,
		Kind:      row.Kind,
		Hash:      row.Hash,
		Email:     row.Email,
		ExpiresAt: row.ExpiresAt.Time,
		CreatedAt: row.CreatedAt.Time,
	}
}

func tokenOrErr(row *tokenRow, err error) (*user.Token, error) {
	if err != nil {
		return nil, err
	}
	return row.toDomain(), nil
}

func (r *repo) CreateUserToken(ctx context.Context, t *user.Token) (*user.Token, error) {
	if err := sqldb.CheckID(t.UserID); err != nil {
		return nil, err
	}
	row := tokenRow{
		UserID:    t.UserID,
		Kind:      t.Kind,
		Hash:      t.Hash,
		Email:     t.Email,
		ExpiresAt: sqldb.T(t.ExpiresAt),
		CreatedAt: sqldb.T(t.CreatedAt),
	}
	if err := sqldb.Insert(ctx, r.db, "user_tokens", &row); err != nil {
		return nil, err
	}
	return row.toDomain(), nil
}

func (r *repo) GetUserToken(ctx context.Context, kind user.TokenKind, hash string) (*user.Token, error) {
	return tokenOrErr(sqldb.Get[tokenRow](ctx, r.db,
		`SELECT * FROM user_tokens WHERE kind = ? AND hash = ? AND expires_at > ?`,
		kind, hash, sqldb.Now()))
}

func (r *repo) GetLatestUserToken(ctx context.Context, userID string, kind user.TokenKind) (*user.Token, error) {
	if err := sqldb.CheckID(userID); err != nil {
		return nil, err
	}
	return tokenOrErr(sqldb.Get[tokenRow](ctx, r.db,
		`SELECT * FROM user_tokens WHERE user_id = ? AND kind = ? ORDER BY created_at DESC, id DESC LIMIT 1`,
		userID, kind))
}

func (r *repo) ConsumeUserToken(ctx context.Context, kind user.TokenKind, hash string) (*user.Token, error) {
	return tokenOrErr(sqldb.Get[tokenRow](ctx, r.db,
		`DELETE FROM user_tokens WHERE kind = ? AND hash = ? AND expires_at > ? RETURNING *`,
		kind, hash, sqldb.Now()))
}

func (r *repo) DeleteUserTokens(ctx context.Context, userID string, kind user.TokenKind) error {
	if err := sqldb.CheckID(userID); err != nil {
		return err
	}
	_, err := sqldb.Exec(ctx, r.db, `DELETE FROM user_tokens WHERE user_id = ? AND kind = ?`, userID, kind)
	return err
}

// DeleteExpiredUserTokens removes the tokens that ran out (reads already
// ignore them) and returns how many it removed.
func (r *repo) DeleteExpiredUserTokens(ctx context.Context) (int64, error) {
	return sqldb.Exec(ctx, r.db, `DELETE FROM user_tokens WHERE expires_at <= ?`, sqldb.Now())
}
