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
}
