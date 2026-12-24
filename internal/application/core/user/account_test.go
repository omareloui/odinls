package user_test

import (
	"context"
	"testing"

	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func echoCreate(_ context.Context, u *user.User) (*user.User, error) {
	cp := *u
	cp.ID = normalID
	return &cp, nil
}

func TestCreateUserCantGrantAuthority(t *testing.T) {
	repo, svc := newSvc(t)
	repo.EXPECT().CreateUser(mock.Anything, mock.Anything).RunAndReturn(echoCreate)
	expectTokenIssue(repo)

	in := &user.User{
		Name:     user.Name{First: "Mal", Last: "Lory"},
		Username: "mallory", Email: "mal@example.com",
		Password: "password1", ConfirmPassword: "password1",
		Role:          user.SuperAdmin,
		Craftsman:     &user.Craftsman{HourlyRate: 1},
		EmailVerified: true,
		OAuthID:       "sub", OAuthProvider: user.Google,
	}
	created, err := svc.CreateUser(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, user.NoAuthority, created.Role)
	assert.Nil(t, created.Craftsman)
	assert.False(t, created.EmailVerified)
	assert.Empty(t, created.OAuthID)
	assert.False(t, created.IsStaff())
}

func googleID() *user.OAuthIdentity {
	return &user.OAuthIdentity{
		Provider: user.Google, Subject: "g-123", Email: "Jane.Doe@Example.com",
		EmailVerified: true, Name: user.Name{First: "Jane"},
	}
}

func TestSignInWithOAuth(t *testing.T) {
	t.Run("returns the linked user", func(t *testing.T) {
		repo, svc := newSvc(t)
		linked := stored(normalID, user.NoAuthority, nil)
		repo.EXPECT().GetUserByOAuth(mock.Anything, user.Google, "g-123").Return(linked, nil)
		got, err := svc.SignInWithOAuth(t.Context(), googleID())
		require.NoError(t, err)
		assert.Same(t, linked, got)
	})

	t.Run("refuses an unverified email", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUserByOAuth(mock.Anything, user.Google, "g-123").Return(nil, errs.ErrDocumentNotFound)
		id := googleID()
		id.EmailVerified = false
		_, err := svc.SignInWithOAuth(t.Context(), id)
		assert.ErrorIs(t, err, user.ErrOAuthEmailUnverified)
	})

	t.Run("doesn't link a user whose email isn't verified", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUserByOAuth(mock.Anything, user.Google, "g-123").Return(nil, errs.ErrDocumentNotFound)
		existing := stored(normalID, user.NoAuthority, nil)
		existing.Email = "jane.doe@example.com"
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, "jane.doe@example.com").Return(existing, nil)
		_, err := svc.SignInWithOAuth(t.Context(), googleID())
		assert.ErrorIs(t, err, user.ErrOAuthEmailTaken)
	})

	t.Run("links a user with the same verified email", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUserByOAuth(mock.Anything, user.Google, "g-123").Return(nil, errs.ErrDocumentNotFound)
		existing := stored(normalID, user.NoAuthority, nil)
		existing.Email = "jane.doe@example.com"
		existing.EmailVerified = true
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, "jane.doe@example.com").Return(existing, nil)
		repo.EXPECT().LinkUserOAuth(mock.Anything, normalID, user.Google, "g-123", "").Return(existing, nil)
		_, err := svc.SignInWithOAuth(t.Context(), googleID())
		assert.NoError(t, err)
	})

	t.Run("creates a verified customer without a password", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUserByOAuth(mock.Anything, user.Google, "g-123").Return(nil, errs.ErrDocumentNotFound)
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, "jane.doe@example.com").Return(nil, errs.ErrDocumentNotFound)
		// The first username is taken.
		repo.EXPECT().CreateUser(mock.Anything, mock.MatchedBy(func(u *user.User) bool { return u.Username == "jane_doe" })).
			Return(nil, errs.ErrDocumentAlreadyExists).Once()
		repo.EXPECT().CreateUser(mock.Anything, mock.Anything).RunAndReturn(echoCreate).Once()

		created, err := svc.SignInWithOAuth(t.Context(), googleID())
		require.NoError(t, err)
		assert.Regexp(t, `^jane_doe_\d{4}$`, created.Username)
		assert.Equal(t, "jane.doe@example.com", created.Email)
		assert.True(t, created.EmailVerified)
		assert.Equal(t, user.NoAuthority, created.Role)
		assert.Equal(t, "g-123", created.OAuthID)
		assert.False(t, created.HasPassword())
	})
}

func TestUpdateProfile(t *testing.T) {
	_, svc := newSvc(t)
	_, err := svc.UpdateProfile(t.Context(), admin, normalID, &user.ProfileUpdate{Name: user.Name{First: "A", Last: "B"}})
	assert.ErrorIs(t, err, errs.ErrForbidden, "only the user themselves")

	repo, svc := newSvc(t)
	repo.EXPECT().UpdateUserProfile(mock.Anything, normalID, user.Name{First: "Jane", Last: "Doe"}, "01001234567").
		Return(stored(normalID, user.NoAuthority, nil), nil)
	_, err = svc.UpdateProfile(t.Context(), normal, normalID, &user.ProfileUpdate{
		Name: user.Name{First: "jane", Last: "doe"}, Phone: "0100 123 4567",
	})
	assert.NoError(t, err)
}

func TestChangePassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.MinCost)
	require.NoError(t, err)
	withPassword := stored(normalID, user.NoAuthority, nil)
	withPassword.Password = string(hash)

	t.Run("only for oneself", func(t *testing.T) {
		_, svc := newSvc(t)
		_, err := svc.ChangePassword(t.Context(), admin, normalID, &user.PasswordChange{})
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("needs the current password", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(withPassword, nil)
		_, err := svc.ChangePassword(t.Context(), normal, normalID, &user.PasswordChange{
			CurrentPassword: "nope", Password: "new-password", ConfirmPassword: "new-password",
		})
		assert.ErrorIs(t, err, user.ErrWrongPassword)
	})

	t.Run("OAuth-only users set their first password", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(stored(normalID, user.NoAuthority, nil), nil)
		repo.EXPECT().SetUserPassword(mock.Anything, normalID, mock.MatchedBy(func(h string) bool {
			return bcrypt.CompareHashAndPassword([]byte(h), []byte("new-password")) == nil
		})).Return(withPassword, nil)
		_, err := svc.ChangePassword(t.Context(), normal, normalID, &user.PasswordChange{
			Password: "new-password", ConfirmPassword: "new-password",
		})
		assert.NoError(t, err)
	})

	t.Run("validates the new password", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(withPassword, nil)
		_, err := svc.ChangePassword(t.Context(), normal, normalID, &user.PasswordChange{
			CurrentPassword: "old-password", Password: "short", ConfirmPassword: "other",
		})
		require.Error(t, err)
		assert.NotErrorIs(t, err, user.ErrWrongPassword)
	})
}
