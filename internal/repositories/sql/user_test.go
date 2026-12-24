package sql

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/ids"
	"github.com/omareloui/odinls/internal/repositories/sql/sqldb"
)

func TestUserCRUD(t *testing.T) {
	tr := newTestRepo(t)

	u := tr.user(func(u *user.User) {
		u.Phone = "01001234567"
		u.Craftsman = &user.Craftsman{HourlyRate: 80}
	})
	assert.True(t, ids.Valid(u.ID))
	assert.Equal(t, "hash", u.Password)
	assert.Equal(t, "01001234567", u.Phone)
	require.NotNil(t, u.Craftsman)
	assert.Equal(t, 80.0, u.Craftsman.HourlyRate)
	assert.False(t, u.CreatedAt.IsZero())

	got, err := tr.GetUserByEmailOrUsername(tr.ctx, u.Username)
	require.NoError(t, err)
	assert.Equal(t, u.ID, got.ID)
	got, err = tr.GetUserByEmailOrUsername(tr.ctx, u.Email)
	require.NoError(t, err)
	assert.Equal(t, u.ID, got.ID)

	// Update keeps the password, an empty phone/picture and the craftsman.
	upd := *u
	upd.Name.First = "Grace"
	upd.Password = "other"
	upd.Phone = ""
	upd.Craftsman = nil
	got, err = tr.UpdateUserByID(tr.ctx, u.ID, &upd)
	require.NoError(t, err)
	assert.Equal(t, "Grace", got.Name.First)
	assert.Equal(t, "hash", got.Password)
	assert.Equal(t, "01001234567", got.Phone)
	require.NotNil(t, got.Craftsman)
	assert.True(t, !got.UpdatedAt.Before(u.UpdatedAt))

	upd.Craftsman = &user.Craftsman{HourlyRate: 95}
	got, err = tr.UpdateUserByID(tr.ctx, u.ID, &upd)
	require.NoError(t, err)
	assert.Equal(t, 95.0, got.Craftsman.HourlyRate)

	got, err = tr.UnsetCraftsmanByID(tr.ctx, u.ID)
	require.NoError(t, err)
	assert.Nil(t, got.Craftsman)
	assert.False(t, got.IsCraftsman())

	got, err = tr.UpdateUserProfile(tr.ctx, u.ID, user.Name{First: "A", Last: "B"}, "")
	require.NoError(t, err)
	assert.Equal(t, user.Name{First: "A", Last: "B"}, got.Name)
	assert.Empty(t, got.Phone, "the profile form clears the phone")

	got, err = tr.SetUserPassword(tr.ctx, u.ID, "newhash")
	require.NoError(t, err)
	assert.Equal(t, "newhash", got.Password)

	got, err = tr.SetUserEmailVerified(tr.ctx, u.ID)
	require.NoError(t, err)
	assert.True(t, got.EmailVerified)

	all, err := tr.GetUsers(tr.ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

func TestUserErrors(t *testing.T) {
	tr := newTestRepo(t)
	u := tr.user()

	_, err := tr.CreateUser(tr.ctx, &user.User{Username: "x" + u.Username, Email: u.Email})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "duplicate email")
	_, err = tr.CreateUser(tr.ctx, &user.User{Username: u.Username, Email: "x" + u.Email})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists, "duplicate username")

	_, err = tr.GetUser(tr.ctx, "not-an-id")
	assert.ErrorIs(t, err, errs.ErrInvalidID)
	_, err = tr.GetUser(tr.ctx, "507f1f77bcf86cd799439011")
	assert.ErrorIs(t, err, errs.ErrInvalidID, "ObjectIDs aren't ids anymore")
	_, err = tr.GetUser(tr.ctx, ids.New())
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.GetUserByEmailOrUsername(tr.ctx, "nobody")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	_, err = tr.UpdateUserByID(tr.ctx, ids.New(), u)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.SetUserPassword(tr.ctx, ids.New(), "x")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.UnsetCraftsmanByID(tr.ctx, ids.New())
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	other := tr.user()
	clash := *other
	clash.Email = u.Email
	_, err = tr.UpdateUserByID(tr.ctx, other.ID, &clash)
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)
}

func TestUserOAuth(t *testing.T) {
	tr := newTestRepo(t)
	u := tr.user(func(u *user.User) { u.Picture = "https://example.com/old.png" })

	_, err := tr.GetUserByOAuth(tr.ctx, user.Google, "sub-1")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	got, err := tr.LinkUserOAuth(tr.ctx, u.ID, user.Google, "sub-1", "")
	require.NoError(t, err)
	assert.Equal(t, user.Google, got.OAuthProvider)
	assert.Equal(t, "sub-1", got.OAuthID)
	assert.True(t, got.EmailVerified)
	assert.Equal(t, "https://example.com/old.png", got.Picture, "an empty picture keeps the current one")

	got, err = tr.GetUserByOAuth(tr.ctx, user.Google, "sub-1")
	require.NoError(t, err)
	assert.Equal(t, u.ID, got.ID)

	// An identity links to one user only.
	other := tr.user()
	_, err = tr.LinkUserOAuth(tr.ctx, other.ID, user.Google, "sub-1", "")
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)

	// Users without an identity don't clash with each other.
	tr.user()
	tr.user()
}

func TestUserTokens(t *testing.T) {
	tr := newTestRepo(t)
	u := tr.user()
	now := time.Now()

	mk := func(hash string, expires time.Time, created time.Time) *user.Token {
		t.Helper()
		tok, err := tr.CreateUserToken(tr.ctx, &user.Token{
			UserID: u.ID, Kind: user.TokenVerifyEmail, Hash: hash, Email: u.Email,
			ExpiresAt: expires, CreatedAt: created,
		})
		require.NoError(t, err)
		return tok
	}

	live := mk("live", now.Add(time.Hour), now.Add(-time.Minute))
	assert.True(t, ids.Valid(live.ID))
	expired := mk("expired", now.Add(-time.Second), now)

	got, err := tr.GetUserToken(tr.ctx, user.TokenVerifyEmail, "live")
	require.NoError(t, err)
	assert.Equal(t, live.ID, got.ID)
	assert.Equal(t, u.Email, got.Email)
	assert.Equal(t, sqldb.Norm(live.ExpiresAt), got.ExpiresAt)

	_, err = tr.GetUserToken(tr.ctx, user.TokenVerifyEmail, "expired")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound, "expired tokens are never returned")
	_, err = tr.ConsumeUserToken(tr.ctx, user.TokenVerifyEmail, "expired")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)
	_, err = tr.GetUserToken(tr.ctx, user.TokenResetPassword, "live")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound, "kinds don't mix")

	latest, err := tr.GetLatestUserToken(tr.ctx, u.ID, user.TokenVerifyEmail)
	require.NoError(t, err)
	assert.Equal(t, expired.ID, latest.ID, "the newest token, expired or not")

	_, err = tr.CreateUserToken(tr.ctx, &user.Token{
		UserID: u.ID, Kind: user.TokenVerifyEmail, Hash: "live", Email: u.Email, ExpiresAt: now.Add(time.Hour),
	})
	assert.ErrorIs(t, err, errs.ErrDocumentAlreadyExists)

	got, err = tr.ConsumeUserToken(tr.ctx, user.TokenVerifyEmail, "live")
	require.NoError(t, err)
	assert.Equal(t, live.ID, got.ID)
	_, err = tr.ConsumeUserToken(tr.ctx, user.TokenVerifyEmail, "live")
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound, "a token is consumed once")

	n, err := tr.DeleteExpiredUserTokens(tr.ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)

	mk("a", now.Add(time.Hour), now)
	mk("b", now.Add(time.Hour), now)
	require.NoError(t, tr.DeleteUserTokens(tr.ctx, u.ID, user.TokenVerifyEmail))
	assert.Equal(t, 0, tr.count("user_tokens"))
	_, err = tr.GetLatestUserToken(tr.ctx, u.ID, user.TokenVerifyEmail)
	assert.ErrorIs(t, err, errs.ErrDocumentNotFound)

	_, err = tr.CreateUserToken(tr.ctx, &user.Token{UserID: ids.New(), Kind: user.TokenVerifyEmail, Hash: "x", ExpiresAt: now})
	assert.ErrorIs(t, err, errs.ErrInvalidID, "unknown user")
}
