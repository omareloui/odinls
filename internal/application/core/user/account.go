package user

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"golang.org/x/crypto/bcrypt"
)

var (
	// ErrOAuthEmailUnverified means the provider didn't verify the email, so
	// it can't be trusted to find or create an account.
	ErrOAuthEmailUnverified = errors.New("the provider didn't verify the email")
	// ErrOAuthEmailTaken means a user with the email exists but never proved
	// they own it, so the identity isn't linked to them automatically (that
	// would hand an account someone else registered to the email's owner, or
	// the other way around).
	ErrOAuthEmailTaken = errors.New("an account with the email exists")
	// ErrWrongPassword means the current password didn't match.
	ErrWrongPassword = errors.New("wrong password")
)

func (s *userService) SignInWithOAuth(ctx context.Context, id *OAuthIdentity) (*User, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*User, error) {
		if id == nil || id.Provider == "" || id.Subject == "" {
			return nil, errs.ErrForbidden
		}

		usr, err := s.repo.GetUserByOAuth(ctx, id.Provider, id.Subject)
		if err == nil {
			return usr, nil
		}
		if !errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, err
		}

		email := s.sanitizer.Lower(s.sanitizer.Trim(id.Email))
		if !id.EmailVerified || email == "" {
			return nil, ErrOAuthEmailUnverified
		}

		existing, err := s.repo.GetUserByEmailOrUsername(ctx, email)
		switch {
		case err == nil:
			if existing.Email != email || !existing.EmailVerified {
				return nil, ErrOAuthEmailTaken
			}
			if existing.OAuthID != "" {
				// Already linked to another identity (e.g. another provider).
				return nil, ErrOAuthEmailTaken
			}
			return s.repo.LinkUserOAuth(ctx, existing.ID, id.Provider, id.Subject, id.Picture)
		case !errors.Is(err, errs.ErrDocumentNotFound):
			return nil, err
		}

		return s.createOAuthUser(ctx, id, email)
	})
}

// createOAuthUser creates a customer for a provider identity. It has no
// password until the user sets one.
func (s *userService) createOAuthUser(ctx context.Context, id *OAuthIdentity, email string) (*User, error) {
	base := usernameFromEmail(email)
	name := id.Name
	if strings.TrimSpace(name.First) == "" {
		name.First = base
	}

	for attempt := range 6 {
		username := base
		if attempt > 0 {
			username = fmt.Sprintf("%s_%s", base, randomDigits(4))
		}

		usr := &User{
			Name:          name,
			Username:      username,
			Email:         email,
			Role:          NoAuthority,
			Picture:       id.Picture,
			OAuthID:       id.Subject,
			OAuthProvider: id.Provider,
			EmailVerified: true,
		}
		if err := s.sanitizer.SanitizeStruct(usr); err != nil {
			return nil, errs.ErrSanitizer
		}
		if verr := s.validator.Validate(usr); verr != nil {
			// No password yet, and providers may not give a last name: the
			// user can fill it in on their profile.
			for _, k := range []string{"Password", "ConfirmPassword", "Name.Last", "Picture"} {
				delete(verr.Errors, k)
			}
			if len(verr.Errors) > 0 {
				return nil, verr
			}
		}
		if usr.Picture != "" && !strings.HasPrefix(usr.Picture, "https://") {
			usr.Picture = ""
		}

		created, err := s.repo.CreateUser(ctx, usr)
		if errors.Is(err, errs.ErrDocumentAlreadyExists) {
			continue // the username is taken
		}
		return created, err
	}
	return nil, errs.ErrDocumentAlreadyExists
}

var nonUsernameChars = regexp.MustCompile(`[^a-z0-9_]+`)

// usernameFromEmail derives a valid username (3-20 chars of [a-z0-9_]) from
// the email's local part.
func usernameFromEmail(email string) string {
	local, _, _ := strings.Cut(strings.ToLower(email), "@")
	u := strings.Trim(nonUsernameChars.ReplaceAllString(local, "_"), "_")
	if len(u) > 20 {
		u = u[:20]
	}
	if len(u) < 3 {
		u = "user" + u
	}
	return u
}

func randomDigits(n int) string {
	var b strings.Builder
	for range n {
		d, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			d = big.NewInt(0)
		}
		b.WriteString(d.String())
	}
	return b.String()
}

func (s *userService) UpdateProfile(ctx context.Context, actor Actor, id string, p *ProfileUpdate) (*User, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*User, error) {
		if actor == nil || actor.ActorID() != id {
			return nil, errs.ErrForbidden
		}
		if err := s.sanitizer.SanitizeStruct(p); err != nil {
			return nil, errs.ErrSanitizer
		}
		if err := s.validator.Validate(p); err != nil {
			return nil, err
		}
		return s.repo.UpdateUserProfile(ctx, id, p.Name, p.Phone)
	})
}

// ChangePassword runs outside a transaction: it's one write, and bcrypt is
// too slow to hold the write lock over.
func (s *userService) ChangePassword(ctx context.Context, actor Actor, id string, c *PasswordChange) (*User, error) {
	if actor == nil || actor.ActorID() != id {
		return nil, errs.ErrForbidden
	}

	curr, err := s.repo.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	if curr.HasPassword() {
		if err := bcrypt.CompareHashAndPassword([]byte(curr.Password), []byte(c.CurrentPassword)); err != nil {
			return nil, ErrWrongPassword
		}
	}

	if err := s.validator.Validate(c); err != nil {
		return nil, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(c.Password), passwordHashCost)
	if err != nil {
		return nil, err
	}
	return s.repo.SetUserPassword(ctx, id, string(hash))
}
