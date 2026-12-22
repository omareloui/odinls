package user

type UserService interface {
	GetUsers(actor Actor) ([]User, error)
	// GetUser returns a user the actor is allowed to view.
	GetUser(actor Actor, id string) (*User, error)
	// GetUserByID is for internal use (e.g. auth) and doesn't authorize.
	GetUserByID(id string) (*User, error)
	GetUserByEmailOrUsername(emailOrUsername string) (*User, error)
	GetUserByEmailOrUsernameFromUser(usr *User) (*User, error)
	CreateUser(user *User) (*User, error)
	UpdateUserByID(actor Actor, id string, user *User) (*User, error)
	UnsetCraftsmanByID(actor Actor, id string) (*User, error)
}
