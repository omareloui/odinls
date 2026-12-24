package user

type UserRepository interface {
	GetUsers() ([]User, error)
	GetUser(id string) (*User, error)
	GetUserByEmailOrUsername(emailOrUsername string) (*User, error)
	GetUserByEmailOrUsernameFromUser(usr *User) (*User, error)
	GetUserByOAuth(provider OAuthProvider, subject string) (*User, error)
	CreateUser(user *User) (*User, error)
	UpdateUserByID(id string, user *User) (*User, error)
	UnsetCraftsmanByID(id string) (*User, error)
	// LinkUserOAuth links the provider identity to the user and marks their
	// email verified. An empty picture keeps the current one.
	LinkUserOAuth(id string, provider OAuthProvider, subject, picture string) (*User, error)
	UpdateUserProfile(id string, name Name, phone string) (*User, error)
	// SetUserPassword stores a password hash.
	SetUserPassword(id, hash string) (*User, error)
	// SetUserEmailVerified marks the user's email verified.
	SetUserEmailVerified(id string) (*User, error)

	// One-time email tokens, looked up by kind and hash. Expired tokens are
	// never returned.

	CreateUserToken(t *Token) (*Token, error)
	GetUserToken(kind TokenKind, hash string) (*Token, error)
	// GetLatestUserToken is the user's newest token of kind, expired or not.
	GetLatestUserToken(userID string, kind TokenKind) (*Token, error)
	// ConsumeUserToken deletes the live token and returns it.
	ConsumeUserToken(kind TokenKind, hash string) (*Token, error)
	DeleteUserTokens(userID string, kind TokenKind) error
}
