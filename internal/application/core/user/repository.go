package user

import "context"

type UserRepository interface {
	GetUsers(ctx context.Context) ([]User, error)
	GetUser(ctx context.Context, id string) (*User, error)
	GetUserByEmailOrUsername(ctx context.Context, emailOrUsername string) (*User, error)
	GetUserByEmailOrUsernameFromUser(ctx context.Context, usr *User) (*User, error)
	GetUserByOAuth(ctx context.Context, provider OAuthProvider, subject string) (*User, error)
	CreateUser(ctx context.Context, user *User) (*User, error)
	UpdateUserByID(ctx context.Context, id string, user *User) (*User, error)
	UnsetCraftsmanByID(ctx context.Context, id string) (*User, error)
	// LinkUserOAuth links the provider identity to the user and marks their
	// email verified. An empty picture keeps the current one.
	LinkUserOAuth(ctx context.Context, id string, provider OAuthProvider, subject, picture string) (*User, error)
	UpdateUserProfile(ctx context.Context, id string, name Name, phone string) (*User, error)
	// SetUserPassword stores a password hash.
	SetUserPassword(ctx context.Context, id, hash string) (*User, error)
	// SetUserEmailVerified marks the user's email verified.
	SetUserEmailVerified(ctx context.Context, id string) (*User, error)

	// One-time email tokens, looked up by kind and hash. Expired tokens are
	// never returned.

	CreateUserToken(ctx context.Context, t *Token) (*Token, error)
	GetUserToken(ctx context.Context, kind TokenKind, hash string) (*Token, error)
	// GetLatestUserToken is the user's newest token of kind, expired or not.
	GetLatestUserToken(ctx context.Context, userID string, kind TokenKind) (*Token, error)
	// ConsumeUserToken deletes the live token and returns it.
	ConsumeUserToken(ctx context.Context, kind TokenKind, hash string) (*Token, error)
	DeleteUserTokens(ctx context.Context, userID string, kind TokenKind) error
}
