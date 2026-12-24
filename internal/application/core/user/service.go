package user

type UserService interface {
	GetUsers(actor Actor) ([]User, error)
	// GetUser returns a user the actor is allowed to view.
	GetUser(actor Actor, id string) (*User, error)
	// GetUserByID is for internal use (e.g. auth) and doesn't authorize.
	GetUserByID(id string) (*User, error)
	GetUserByEmailOrUsername(emailOrUsername string) (*User, error)
	GetUserByEmailOrUsernameFromUser(user *User) (*User, error)
	// CreateUser signs up a customer: whatever the input says, the new user
	// has no authority, isn't a craftsman and has an unverified email.
	CreateUser(user *User) (*User, error)
	UpdateUserByID(actor Actor, id string, user *User) (*User, error)
	UnsetCraftsmanByID(actor Actor, id string) (*User, error)

	// SignInWithOAuth returns the user for a provider identity: the one
	// already linked to it, else the one with the same (verified on both
	// sides) email, which gets linked, else a new customer. It doesn't
	// authorize: the identity must come from the provider, not the request.
	SignInWithOAuth(identity *OAuthIdentity) (*User, error)
	// UpdateProfile updates the actor's own name and phone.
	UpdateProfile(actor Actor, id string, profile *ProfileUpdate) (*User, error)
	// ChangePassword changes the actor's own password. Users with a password
	// must give the current one; OAuth-only users set their first one.
	ChangePassword(actor Actor, id string, change *PasswordChange) (*User, error)

	// Email verification and password reset, by one-time links sent by
	// email (see the VerificationRequested and PasswordResetRequested
	// events).

	// RequestEmailVerification emails the actor a new verification link,
	// unless they're verified already. It's ErrTokenCooldown right after
	// another one.
	RequestEmailVerification(actor Actor) error
	// VerifyEmail marks the token's user verified. It doesn't authorize:
	// holding the token is the proof.
	VerifyEmail(token string) (*User, error)
	// RequestPasswordReset emails a reset link to the user with email. It
	// succeeds whether or not such a user exists, so it can't be used to
	// probe for accounts.
	RequestPasswordReset(email string) error
	// CheckPasswordResetToken reports whether a reset token is still good,
	// without using it.
	CheckPasswordResetToken(token string) error
	// ResetPassword sets the token's user's password and verifies their
	// email (the link went to it).
	ResetPassword(token string, reset *PasswordReset) (*User, error)
}
