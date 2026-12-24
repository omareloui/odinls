package user_test

import (
	"context"
	"testing"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/omareloui/formmap"
	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/application/core/user"
	user_mock "github.com/omareloui/odinls/internal/application/core/user/mocks"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

// expectTokenIssue lets the service issue a token with no earlier one.
func expectTokenIssue(repo *user_mock.MockUserRepository) {
	repo.EXPECT().GetLatestUserToken(mock.Anything, mock.Anything, mock.Anything).Return(nil, errs.ErrDocumentNotFound).Maybe()
	repo.EXPECT().DeleteUserTokens(mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	repo.EXPECT().CreateUserToken(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, t *user.Token) (*user.Token, error) { return t, nil }).Maybe()
}

func newSvcWithEvents(t *testing.T) (*user_mock.MockUserRepository, user.UserService, *events.Recorder) {
	repo := user_mock.NewMockUserRepository(t)
	v := formmap.NewValidator()
	_ = v.RegisterValidation("not_blank", func(validator.FieldLevel) bool { return true })
	_ = v.RegisterValidation("alphanum_with_underscore", func(validator.FieldLevel) bool { return true })
	rec := &events.Recorder{}
	return repo, user.NewUserService(repo, nil, v, conformadaptor.NewSanitizer(), rec), rec
}

// captureToken records the token the service stores.
func captureToken(repo *user_mock.MockUserRepository) *user.Token {
	saved := new(user.Token)
	repo.EXPECT().GetLatestUserToken(mock.Anything, mock.Anything, mock.Anything).Return(nil, errs.ErrDocumentNotFound)
	repo.EXPECT().DeleteUserTokens(mock.Anything, mock.Anything, mock.Anything).Return(nil)
	repo.EXPECT().CreateUserToken(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, t *user.Token) (*user.Token, error) {
		*saved = *t
		return t, nil
	})
	return saved
}

func TestCreateUserSendsVerification(t *testing.T) {
	repo, svc, rec := newSvcWithEvents(t)
	repo.EXPECT().CreateUser(mock.Anything, mock.Anything).RunAndReturn(echoCreate)
	saved := captureToken(repo)

	_, err := svc.CreateUser(t.Context(), &user.User{
		Name:     user.Name{First: "Jane", Last: "Doe"},
		Username: "jane", Email: "Jane@Example.com",
		Password: "password1", ConfirmPassword: "password1",
	})
	require.NoError(t, err)

	evs := rec.Events()
	require.Len(t, evs, 1)
	ev, ok := evs[0].(user.VerificationRequested)
	require.True(t, ok)
	assert.Equal(t, "jane@example.com", ev.Email)
	assert.NotEmpty(t, ev.Token)

	// Only the hash is stored, bound to the email it went to.
	assert.Equal(t, user.TokenVerifyEmail, saved.Kind)
	assert.NotEqual(t, ev.Token, saved.Hash)
	assert.Len(t, saved.Hash, 64)
	assert.Equal(t, "jane@example.com", saved.Email)
	assert.WithinDuration(t, time.Now().Add(user.VerifyEmailTTL), saved.ExpiresAt, time.Minute)
}

func TestRequestEmailVerification(t *testing.T) {
	t.Run("needs an actor", func(t *testing.T) {
		_, svc, _ := newSvcWithEvents(t)
		assert.ErrorIs(t, svc.RequestEmailVerification(t.Context(), nil), errs.ErrForbidden)
	})

	t.Run("skips verified users", func(t *testing.T) {
		repo, svc, rec := newSvcWithEvents(t)
		u := stored(normalID, user.NoAuthority, nil)
		u.EmailVerified = true
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(u, nil)
		require.NoError(t, svc.RequestEmailVerification(t.Context(), normal))
		assert.Empty(t, rec.Events())
	})

	t.Run("cools down", func(t *testing.T) {
		repo, svc, rec := newSvcWithEvents(t)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(stored(normalID, user.NoAuthority, nil), nil)
		repo.EXPECT().GetLatestUserToken(mock.Anything, normalID, user.TokenVerifyEmail).
			Return(&user.Token{CreatedAt: time.Now().Add(-10 * time.Second)}, nil)
		assert.ErrorIs(t, svc.RequestEmailVerification(t.Context(), normal), user.ErrTokenCooldown)
		assert.Empty(t, rec.Events())
	})

	t.Run("sends a new link after the cooldown", func(t *testing.T) {
		repo, svc, rec := newSvcWithEvents(t)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(stored(normalID, user.NoAuthority, nil), nil)
		repo.EXPECT().GetLatestUserToken(mock.Anything, normalID, user.TokenVerifyEmail).
			Return(&user.Token{CreatedAt: time.Now().Add(-2 * time.Minute)}, nil)
		repo.EXPECT().DeleteUserTokens(mock.Anything, normalID, user.TokenVerifyEmail).Return(nil)
		repo.EXPECT().CreateUserToken(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, t *user.Token) (*user.Token, error) { return t, nil })
		require.NoError(t, svc.RequestEmailVerification(t.Context(), normal))
		assert.Len(t, rec.Events(), 1)
	})
}

func TestVerifyEmail(t *testing.T) {
	t.Run("rejects unknown tokens", func(t *testing.T) {
		repo, svc, _ := newSvcWithEvents(t)
		repo.EXPECT().ConsumeUserToken(mock.Anything, user.TokenVerifyEmail, mock.Anything).Return(nil, errs.ErrDocumentNotFound)
		_, err := svc.VerifyEmail(t.Context(), "nope")
		assert.ErrorIs(t, err, user.ErrInvalidToken)

		_, err = svc.VerifyEmail(t.Context(), "")
		assert.ErrorIs(t, err, user.ErrInvalidToken)
	})

	t.Run("rejects a token for an email the user no longer has", func(t *testing.T) {
		repo, svc, _ := newSvcWithEvents(t)
		u := stored(normalID, user.NoAuthority, nil)
		repo.EXPECT().ConsumeUserToken(mock.Anything, user.TokenVerifyEmail, mock.Anything).
			Return(&user.Token{UserID: normalID, Email: "old@example.com"}, nil)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(u, nil)
		_, err := svc.VerifyEmail(t.Context(), "tok")
		assert.ErrorIs(t, err, user.ErrInvalidToken)
	})

	t.Run("verifies", func(t *testing.T) {
		repo, svc, _ := newSvcWithEvents(t)
		u := stored(normalID, user.NoAuthority, nil)
		repo.EXPECT().ConsumeUserToken(mock.Anything, user.TokenVerifyEmail, mock.Anything).
			Return(&user.Token{UserID: normalID, Email: u.Email}, nil)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(u, nil)
		verified := *u
		verified.EmailVerified = true
		repo.EXPECT().SetUserEmailVerified(mock.Anything, normalID).Return(&verified, nil)
		got, err := svc.VerifyEmail(t.Context(), "tok")
		require.NoError(t, err)
		assert.True(t, got.EmailVerified)
	})
}

func TestRequestPasswordReset(t *testing.T) {
	t.Run("is silent about unknown emails", func(t *testing.T) {
		repo, svc, rec := newSvcWithEvents(t)
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, "nobody@example.com").Return(nil, errs.ErrDocumentNotFound)
		require.NoError(t, svc.RequestPasswordReset(t.Context(), "  Nobody@Example.com "))
		assert.Empty(t, rec.Events())
	})

	t.Run("doesn't send to usernames", func(t *testing.T) {
		repo, svc, rec := newSvcWithEvents(t)
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, "some_one03").Return(stored(normalID, user.NoAuthority, nil), nil)
		require.NoError(t, svc.RequestPasswordReset(t.Context(), "some_one03"))
		assert.Empty(t, rec.Events())
	})

	t.Run("is silent while cooling down", func(t *testing.T) {
		repo, svc, rec := newSvcWithEvents(t)
		u := stored(normalID, user.NoAuthority, nil)
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, u.Email).Return(u, nil)
		repo.EXPECT().GetLatestUserToken(mock.Anything, normalID, user.TokenResetPassword).
			Return(&user.Token{CreatedAt: time.Now()}, nil)
		require.NoError(t, svc.RequestPasswordReset(t.Context(), u.Email))
		assert.Empty(t, rec.Events())
	})

	t.Run("sends a reset link", func(t *testing.T) {
		repo, svc, rec := newSvcWithEvents(t)
		u := stored(normalID, user.NoAuthority, nil)
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, u.Email).Return(u, nil)
		saved := captureToken(repo)
		require.NoError(t, svc.RequestPasswordReset(t.Context(), u.Email))

		evs := rec.Events()
		require.Len(t, evs, 1)
		ev := evs[0].(user.PasswordResetRequested)
		assert.Equal(t, u.Email, ev.Email)
		assert.Equal(t, user.TokenResetPassword, saved.Kind)
		assert.WithinDuration(t, time.Now().Add(user.ResetPasswordTTL), saved.ExpiresAt, time.Minute)
	})
}

func TestResetPassword(t *testing.T) {
	good := &user.PasswordReset{Password: "new-password", ConfirmPassword: "new-password"}

	t.Run("validates before using the token", func(t *testing.T) {
		_, svc, _ := newSvcWithEvents(t)
		_, err := svc.ResetPassword(t.Context(), "tok", &user.PasswordReset{Password: "new-password", ConfirmPassword: "other"})
		require.Error(t, err)
		var verr *formmap.ValidationError
		assert.ErrorAs(t, err, &verr)
	})

	t.Run("rejects used or expired tokens", func(t *testing.T) {
		repo, svc, _ := newSvcWithEvents(t)
		repo.EXPECT().ConsumeUserToken(mock.Anything, user.TokenResetPassword, mock.Anything).Return(nil, errs.ErrDocumentNotFound)
		_, err := svc.ResetPassword(t.Context(), "tok", good)
		assert.ErrorIs(t, err, user.ErrInvalidToken)
	})

	t.Run("sets the password and verifies the email", func(t *testing.T) {
		repo, svc, _ := newSvcWithEvents(t)
		u := stored(normalID, user.NoAuthority, nil)
		repo.EXPECT().ConsumeUserToken(mock.Anything, user.TokenResetPassword, mock.Anything).
			Return(&user.Token{UserID: normalID, Email: u.Email}, nil)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(u, nil)

		var hash string
		repo.EXPECT().SetUserPassword(mock.Anything, normalID, mock.Anything).RunAndReturn(func(_ context.Context, _ string, h string) (*user.User, error) {
			hash = h
			return u, nil
		})
		repo.EXPECT().SetUserEmailVerified(mock.Anything, normalID).Return(u, nil)
		repo.EXPECT().DeleteUserTokens(mock.Anything, normalID, user.TokenResetPassword).Return(nil)

		_, err := svc.ResetPassword(t.Context(), "tok", good)
		require.NoError(t, err)
		assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(hash), []byte("new-password")))
	})
}

func TestCheckPasswordResetToken(t *testing.T) {
	repo, svc, _ := newSvcWithEvents(t)
	u := stored(normalID, user.NoAuthority, nil)
	repo.EXPECT().GetUserToken(mock.Anything, user.TokenResetPassword, mock.Anything).
		Return(&user.Token{UserID: normalID, Email: u.Email}, nil)
	repo.EXPECT().GetUser(mock.Anything, normalID).Return(u, nil)
	assert.NoError(t, svc.CheckPasswordResetToken(t.Context(), "tok"))
	assert.ErrorIs(t, svc.CheckPasswordResetToken(t.Context(), ""), user.ErrInvalidToken)
}
