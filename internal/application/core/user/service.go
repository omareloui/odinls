package user

import "context"

type UserService interface {
	GetUsers(ctx context.Context, actor Actor) ([]User, error)
	// GetUser returns a user the actor is allowed to view.
	GetUser(ctx context.Context, actor Actor, id string) (*User, error)
	// GetUserByID is for internal use (e.g. auth) and doesn't authorize.
	GetUserByID(ctx context.Context, id string) (*User, error)
	GetUserByEmailOrUsername(ctx context.Context, emailOrUsername string) (*User, error)
	GetUserByEmailOrUsernameFromUser(ctx context.Context, user *User) (*User, error)
	// CreateUser signs up a customer: whatever the input says, the new user
	// has no authority, isn't a craftsman and has an unverified email.
	CreateUser(ctx context.Context, user *User) (*User, error)
	UpdateUserByID(ctx context.Context, actor Actor, id string, user *User) (*User, error)
	UnsetCraftsmanByID(ctx context.Context, actor Actor, id string) (*User, error)

	// SignInWithOAuth returns the user for a provider identity: the one
	// already linked to it, else the one with the same (verified on both
	// sides) email, which gets linked, else a new customer. It doesn't
	// authorize: the identity must come from the provider, not the request.
	SignInWithOAuth(ctx context.Context, identity *OAuthIdentity) (*User, error)
	// UpdateProfile updates the actor's own name and phone.
	UpdateProfile(ctx context.Context, actor Actor, id string, profile *ProfileUpdate) (*User, error)
	// ChangePassword changes the actor's own password. Users with a password
	// must give the current one; OAuth-only users set their first one.
	ChangePassword(ctx context.Context, actor Actor, id string, change *PasswordChange) (*User, error)

	// Email verification and password reset, by one-time links sent by
	// email (see the VerificationRequested and PasswordResetRequested
	// events).

	// RequestEmailVerification emails the actor a new verification link,
	// unless they're verified already. It's ErrTokenCooldown right after
	// another one.
	RequestEmailVerification(ctx context.Context, actor Actor) error
	// VerifyEmail marks the token's user verified. It doesn't authorize:
	// holding the token is the proof.
	VerifyEmail(ctx context.Context, token string) (*User, error)
	// RequestPasswordReset emails a reset link to the user with email. It
	// succeeds whether or not such a user exists, so it can't be used to
	// probe for accounts.
	RequestPasswordReset(ctx context.Context, email string) error
	// CheckPasswordResetToken reports whether a reset token is still good,
	// without using it.
	CheckPasswordResetToken(ctx context.Context, token string) error
	// ResetPassword sets the token's user's password and verifies their
	// email (the link went to it).
	ResetPassword(ctx context.Context, token string, reset *PasswordReset) (*User, error)
}
