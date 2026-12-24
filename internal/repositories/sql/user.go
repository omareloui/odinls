package sql

import (
	"context"
	stdsql "database/sql"

	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

type userRow struct {
	ID            string            `db:"id"`
	Username      string            `db:"username"`
	Email         string            `db:"email"`
	PasswordHash  string            `db:"password_hash"`
	FirstName     string            `db:"first_name"`
	LastName      string            `db:"last_name"`
	Phone         string            `db:"phone"`
	Role          user.RoleEnum     `db:"role"`
	EmailVerified bool              `db:"email_verified"`
	PictureURL    string            `db:"picture_url"`
	OAuthProvider stdsql.NullString `db:"oauth_provider"`
	OAuthID       stdsql.NullString `db:"oauth_id"`
	CreatedAt     sqldb.Time        `db:"created_at"`
	UpdatedAt     sqldb.Time        `db:"updated_at"`
}

// userRead is a user with its craftsman row, if any.
type userRead struct {
	userRow
	HourlyRate stdsql.NullFloat64 `db:"hourly_rate"`
}

const userSelect = `SELECT u.*, c.hourly_rate FROM users u LEFT JOIN craftsmen c ON c.user_id = u.id`

func userFromDomain(u *user.User) userRow {
	return userRow{
		ID:            u.ID,
		Username:      u.Username,
		Email:         u.Email,
		PasswordHash:  u.Password,
		FirstName:     u.Name.First,
		LastName:      u.Name.Last,
		Phone:         u.Phone,
		Role:          u.Role,
		EmailVerified: u.EmailVerified,
		PictureURL:    u.Picture,
		OAuthProvider: sqldb.NullString(string(u.OAuthProvider)),
		OAuthID:       sqldb.NullString(u.OAuthID),
		CreatedAt:     sqldb.T(u.CreatedAt),
		UpdatedAt:     sqldb.T(u.UpdatedAt),
	}
}

func (row *userRead) toDomain() user.User {
	u := user.User{
		ID:            row.ID,
		Name:          user.Name{First: row.FirstName, Last: row.LastName},
		Username:      row.Username,
		Email:         row.Email,
		Password:      row.PasswordHash,
		Phone:         row.Phone,
		Role:          row.Role,
		EmailVerified: row.EmailVerified,
		Picture:       row.PictureURL,
		OAuthID:       row.OAuthID.String,
		OAuthProvider: user.OAuthProvider(row.OAuthProvider.String),
		CreatedAt:     row.CreatedAt.Time,
		UpdatedAt:     row.UpdatedAt.Time,
	}
	if row.HourlyRate.Valid {
		u.Craftsman = &user.Craftsman{HourlyRate: row.HourlyRate.Float64}
	}
	return u
}

func (r *repo) findUsers(ctx context.Context, where string, args ...any) ([]user.User, error) {
	rows, err := sqldb.Select[userRead](ctx, r.db, userSelect+" "+where, args...)
	if err != nil {
		return nil, err
	}
	out := make([]user.User, len(rows))
	for i := range rows {
		out[i] = rows[i].toDomain()
	}
	return out, nil
}

func (r *repo) findUser(ctx context.Context, where string, args ...any) (*user.User, error) {
	return first(r.findUsers(ctx, where+" LIMIT 1", args...))
}

// usersByIDs loads the users with ids, keyed by id.
func (r *repo) usersByIDs(ctx context.Context, ids []string) (map[string]*user.User, error) {
	ids = validIDs(ids)
	out := make(map[string]*user.User, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	where, args, err := sqldb.In("WHERE u.id IN (?)", ids)
	if err != nil {
		return nil, err
	}
	users, err := r.findUsers(ctx, where, args...)
	if err != nil {
		return nil, err
	}
	for i := range users {
		out[users[i].ID] = &users[i]
	}
	return out, nil
}

func (r *repo) GetUsers(ctx context.Context) ([]user.User, error) {
	return r.findUsers(ctx, "ORDER BY u.id")
}

func (r *repo) GetUser(ctx context.Context, id string) (*user.User, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	return r.findUser(ctx, "WHERE u.id = ?", id)
}

func (r *repo) GetUserByEmailOrUsernameFromUser(ctx context.Context, usr *user.User) (*user.User, error) {
	return r.findUser(ctx, "WHERE u.email = ? OR u.username = ? ORDER BY u.id", usr.Email, usr.Username)
}

func (r *repo) GetUserByEmailOrUsername(ctx context.Context, emailOrUsername string) (*user.User, error) {
	return r.GetUserByEmailOrUsernameFromUser(ctx, &user.User{Email: emailOrUsername, Username: emailOrUsername})
}

func (r *repo) GetUserByOAuth(ctx context.Context, provider user.OAuthProvider, subject string) (*user.User, error) {
	return r.findUser(ctx, "WHERE u.oauth_provider = ? AND u.oauth_id = ?", string(provider), subject)
}

func (r *repo) CreateUser(ctx context.Context, u *user.User) (*user.User, error) {
	row := userFromDomain(u)
	row.ID = ""
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := sqldb.Insert(ctx, r.db, "users", &row); err != nil {
			return err
		}
		if u.Craftsman != nil {
			return r.setCraftsman(ctx, row.ID, u.Craftsman)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetUser(ctx, row.ID)
}

func (r *repo) setCraftsman(ctx context.Context, userID string, c *user.Craftsman) error {
	_, err := sqldb.Exec(ctx, r.db,
		`INSERT INTO craftsmen (user_id, hourly_rate) VALUES (?, ?)
		 ON CONFLICT (user_id) DO UPDATE SET hourly_rate = excluded.hourly_rate`,
		userID, c.HourlyRate)
	return err
}

// UpdateUserByID saves the user's details. The password is never touched
// (it has its own method); an empty phone or picture and a nil craftsman
// keep the stored ones.
func (r *repo) UpdateUserByID(ctx context.Context, id string, u *user.User) (*user.User, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	row := userFromDomain(u)
	err := r.tx(ctx, func(ctx context.Context) error {
		err := sqldb.ExecOne(ctx, r.db, `UPDATE users SET
			username = ?, email = ?, first_name = ?, last_name = ?,
			phone = COALESCE(NULLIF(?, ''), phone),
			role = ?, email_verified = ?,
			picture_url = COALESCE(NULLIF(?, ''), picture_url),
			oauth_provider = COALESCE(?, oauth_provider),
			oauth_id = COALESCE(?, oauth_id),
			updated_at = ?
			WHERE id = ?`,
			row.Username, row.Email, row.FirstName, row.LastName,
			row.Phone,
			row.Role, row.EmailVerified,
			row.PictureURL,
			row.OAuthProvider,
			row.OAuthID,
			sqldb.Now(),
			id)
		if err != nil {
			return err
		}
		if u.Craftsman != nil {
			return r.setCraftsman(ctx, id, u.Craftsman)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetUser(ctx, id)
}

func (r *repo) UnsetCraftsmanByID(ctx context.Context, id string) (*user.User, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	err := r.tx(ctx, func(ctx context.Context) error {
		if err := r.touchUser(ctx, id); err != nil {
			return err
		}
		_, err := sqldb.Exec(ctx, r.db, `DELETE FROM craftsmen WHERE user_id = ?`, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return r.GetUser(ctx, id)
}

func (r *repo) LinkUserOAuth(ctx context.Context, id string, provider user.OAuthProvider, subject, picture string) (*user.User, error) {
	return r.setUser(ctx, id,
		`oauth_provider = ?, oauth_id = ?, email_verified = 1, picture_url = COALESCE(NULLIF(?, ''), picture_url)`,
		string(provider), subject, picture)
}

func (r *repo) UpdateUserProfile(ctx context.Context, id string, name user.Name, phone string) (*user.User, error) {
	return r.setUser(ctx, id, `first_name = ?, last_name = ?, phone = ?`, name.First, name.Last, phone)
}

func (r *repo) SetUserPassword(ctx context.Context, id, hash string) (*user.User, error) {
	return r.setUser(ctx, id, `password_hash = ?`, hash)
}

func (r *repo) SetUserEmailVerified(ctx context.Context, id string) (*user.User, error) {
	return r.setUser(ctx, id, `email_verified = 1`)
}

func (r *repo) touchUser(ctx context.Context, id string) error {
	return sqldb.ExecOne(ctx, r.db, `UPDATE users SET updated_at = ? WHERE id = ?`, sqldb.Now(), id)
}

// setUser runs `UPDATE users SET <set>, updated_at = now` on the user and
// returns it.
func (r *repo) setUser(ctx context.Context, id, set string, args ...any) (*user.User, error) {
	if err := sqldb.CheckID(id); err != nil {
		return nil, err
	}
	args = append(args, sqldb.Now(), id)
	if err := sqldb.ExecOne(ctx, r.db, `UPDATE users SET `+set+`, updated_at = ? WHERE id = ?`, args...); err != nil {
		return nil, err
	}
	return r.GetUser(ctx, id)
}
