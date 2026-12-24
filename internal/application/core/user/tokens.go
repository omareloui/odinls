package user

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

// TokenKind is what a one-time email token is for.
type TokenKind string

const (
	TokenVerifyEmail   TokenKind = "VERIFY_EMAIL"
	TokenResetPassword TokenKind = "RESET_PASSWORD"
)

const (
	// VerifyEmailTTL is how long an email verification link works.
	VerifyEmailTTL = 48 * time.Hour
	// ResetPasswordTTL is how long a password reset link works.
	ResetPasswordTTL = time.Hour
	// tokenCooldown is the least time between two emails of the same kind
	// to one user, so the forms can't be used to flood an inbox.
	tokenCooldown = time.Minute
)

var (
	// ErrInvalidToken is an unknown, used or expired email token.
	ErrInvalidToken = errors.New("this link is invalid or has expired")
	// ErrTokenCooldown is a request for another email right after one was
	// sent.
	ErrTokenCooldown = errors.New("we just sent you an email, try again in a minute")
)

// Token is a one-time token sent by email (verification, password reset).
// Only its hash is stored, so a database leak doesn't hand out live links.
type Token struct {
	ID     string    `bson:"_id,omitempty"`
	UserID string    `bson:"user_id"`
	Kind   TokenKind `bson:"kind"`
	Hash   string    `bson:"hash"`
	// Email is the address the token was sent to. The token is only good
	// while the user still has it.
	Email     string    `bson:"email"`
	ExpiresAt time.Time `bson:"expires_at"`
	CreatedAt time.Time `bson:"created_at"`
}

// PasswordReset is a new password set through a reset link.
type PasswordReset struct {
	Password        string `formfield:"password" validate:"required,min=8,max=64,not_blank"`
	ConfirmPassword string `formfield:"cpassword" validate:"eqfield=Password"`
}

// Events, published after the token is saved. Token is the raw token for the
// link; it's never stored.

// VerificationRequested asks to email the user an email verification link.
type VerificationRequested struct {
	UserID string
	Name   Name
	Email  string
	Token  string
}

// PasswordResetRequested asks to email the user a password reset link.
type PasswordResetRequested struct {
	UserID string
	Name   Name
	Email  string
	Token  string
}

func (VerificationRequested) EventName() string  { return "user.verification_requested" }
func (PasswordResetRequested) EventName() string { return "user.password_reset_requested" }

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func newRawToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// issueToken replaces usr's tokens of kind with a new one and returns it
// raw. It's ErrTokenCooldown when the last one is too recent.
func (s *userService) issueToken(ctx context.Context, usr *User, kind TokenKind, ttl time.Duration) (string, error) {
	now := time.Now()
	last, err := s.repo.GetLatestUserToken(ctx, usr.ID, kind)
	switch {
	case err == nil:
		if now.Sub(last.CreatedAt) < tokenCooldown {
			return "", ErrTokenCooldown
		}
	case !errors.Is(err, errs.ErrDocumentNotFound):
		return "", err
	}

	raw, err := newRawToken()
	if err != nil {
		return "", err
	}
	// Only the newest link works.
	if err := s.repo.DeleteUserTokens(ctx, usr.ID, kind); err != nil {
		return "", err
	}
	if _, err := s.repo.CreateUserToken(ctx, &Token{
		UserID:    usr.ID,
		Kind:      kind,
		Hash:      hashToken(raw),
		Email:     usr.Email,
		ExpiresAt: now.Add(ttl),
	}); err != nil {
		return "", err
	}
	return raw, nil
}

// tokenUser returns the user of a live token, if they still have the email
// it was sent to.
func (s *userService) tokenUser(ctx context.Context, t *Token) (*User, error) {
	usr, err := s.repo.GetUser(ctx, t.UserID)
	if errors.Is(err, errs.ErrDocumentNotFound) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	if usr.Email != t.Email {
		return nil, ErrInvalidToken
	}
	return usr, nil
}

func (s *userService) sendVerification(ctx context.Context, usr *User) error {
	raw, err := s.issueToken(ctx, usr, TokenVerifyEmail, VerifyEmailTTL)
	if err != nil {
		return err
	}
	s.events.Publish(ctx, VerificationRequested{
		UserID: usr.ID, Name: usr.Name, Email: usr.Email, Token: raw,
	})
	return nil
}

func (s *userService) RequestEmailVerification(ctx context.Context, actor Actor) error {
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if actor == nil || actor.ActorID() == "" {
			return errs.ErrForbidden
		}
		usr, err := s.repo.GetUser(ctx, actor.ActorID())
		if err != nil {
			return err
		}
		if usr.EmailVerified {
			return nil
		}
		return s.sendVerification(ctx, usr)
	})
}

func (s *userService) VerifyEmail(ctx context.Context, token string) (*User, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*User, error) {
		if token == "" {
			return nil, ErrInvalidToken
		}
		t, err := s.repo.ConsumeUserToken(ctx, TokenVerifyEmail, hashToken(token))
		if errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, ErrInvalidToken
		}
		if err != nil {
			return nil, err
		}
		usr, err := s.tokenUser(ctx, t)
		if err != nil {
			return nil, err
		}
		if usr.EmailVerified {
			return usr, nil
		}
		return s.repo.SetUserEmailVerified(ctx, usr.ID)
	})
}

func (s *userService) RequestPasswordReset(ctx context.Context, email string) error {
	return s.tx.WithinTx(ctx, func(ctx context.Context) error {
		email = s.sanitizer.Lower(s.sanitizer.Trim(email))
		if email == "" {
			return nil
		}
		usr, err := s.repo.GetUserByEmailOrUsername(ctx, email)
		// Whether an account exists is nobody's business: unknown emails (and
		// usernames) succeed silently.
		if errors.Is(err, errs.ErrDocumentNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if usr.Email != email {
			return nil
		}

		raw, err := s.issueToken(ctx, usr, TokenResetPassword, ResetPasswordTTL)
		if errors.Is(err, ErrTokenCooldown) {
			logger.FromCtx(ctx).Info("password reset asked again too soon", zap.String("user_id", usr.ID))
			return nil
		}
		if err != nil {
			return err
		}
		s.events.Publish(ctx, PasswordResetRequested{
			UserID: usr.ID, Name: usr.Name, Email: usr.Email, Token: raw,
		})
		return nil
	})
}

func (s *userService) CheckPasswordResetToken(ctx context.Context, token string) error {
	if token == "" {
		return ErrInvalidToken
	}
	t, err := s.repo.GetUserToken(ctx, TokenResetPassword, hashToken(token))
	if errors.Is(err, errs.ErrDocumentNotFound) {
		return ErrInvalidToken
	}
	if err != nil {
		return err
	}
	_, err = s.tokenUser(ctx, t)
	return err
}

func (s *userService) ResetPassword(ctx context.Context, token string, reset *PasswordReset) (*User, error) {
	if token == "" {
		return nil, ErrInvalidToken
	}
	// Validate first, so a typo doesn't burn the link.
	if verr := s.validator.Validate(reset); verr != nil {
		return nil, verr
	}
	// Hash before the transaction: bcrypt is too slow to hold it over.
	hash, err := bcrypt.GenerateFromPassword([]byte(reset.Password), passwordHashCost)
	if err != nil {
		return nil, err
	}

	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*User, error) {

		t, err := s.repo.ConsumeUserToken(ctx, TokenResetPassword, hashToken(token))
		if errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, ErrInvalidToken
		}
		if err != nil {
			return nil, err
		}
		usr, err := s.tokenUser(ctx, t)
		if err != nil {
			return nil, err
		}

		if _, err := s.repo.SetUserPassword(ctx, usr.ID, string(hash)); err != nil {
			return nil, err
		}
		// Opening the link proved they own the email.
		if !usr.EmailVerified {
			if _, err := s.repo.SetUserEmailVerified(ctx, usr.ID); err != nil {
				return nil, err
			}
		}
		if err := s.repo.DeleteUserTokens(ctx, usr.ID, TokenResetPassword); err != nil {
			logger.FromCtx(ctx).Error("deleting used reset tokens", zap.String("user_id", usr.ID), zap.Error(err))
		}
		return s.repo.GetUser(ctx, usr.ID)
	})
}
