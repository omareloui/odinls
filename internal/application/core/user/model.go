package user

import (
	"time"
)

type Name struct {
	First string `json:"first" formfield:"first_name" bson:"first" conform:"name" validate:"required,not_blank"`
	Last  string `json:"last" formfield:"last_name" bson:"last" conform:"name" validate:"required,not_blank"`
}

func (n Name) FullName() string {
	if n.First == "" && n.Last == "" {
		return ""
	}
	if n.First == "" {
		return n.Last
	}
	if n.Last == "" {
		return n.First
	}
	return n.First + " " + n.Last
}

type User struct {
	ID              string   `json:"id" formfield:"-" bson:"_id,omitempty"`
	Name            Name     `json:"name" formfield:"name" bson:"name" validate:"required"`
	Username        string   `json:"username" formfield:"username" bson:"username" conform:"trim,lower" validate:"required,min=3,max=64,alphanum_with_underscore,not_blank"`
	Email           string   `json:"email" formfield:"email" bson:"email" conform:"email,lower" validate:"required,email,not_blank"`
	Password        string   `json:"password" formfield:"password" bson:"password" validate:"required,min=8,max=64,not_blank"`
	ConfirmPassword string   `json:"-" bson:"-" formfield:"cpassword" validate:"eqfield=Password"`
	Phone           string   `json:"phone" formfield:"-" bson:"phone,omitempty" conform:"num"`
	Role            RoleEnum `json:"role" formfield:"-" bson:"role"`
	// EmailVerified is set once the user proved they own Email (for now,
	// only by signing in with a provider that verified it).
	EmailVerified bool `json:"email_verified" formfield:"-" bson:"email_verified"`

	Picture string `json:"picture_url" formfield:"picture_url" bson:"picture_url,omitempty" validate:"omitempty,url"`

	OAuthID       string        `json:"oauth_id,omitzero" bson:"oauth_id,omitempty" validate:"omitempty"`
	OAuthProvider OAuthProvider `json:"oauth_provider,omitzero" bson:"oauth_provider,omitempty" validate:"omitempty"`

	CreatedAt time.Time `json:"created_at" bson:"created_at"`
	UpdatedAt time.Time `json:"updated_at" bson:"updated_at"`

	Craftsman *Craftsman `json:"craftsman" formfield:"craftsman" bson:"craftsman,omitempty"`
}

type Craftsman struct {
	HourlyRate float64 `json:"hourly_rate" formfield:"hourly_rate" bson:"hourly_rate,omitempty" validate:"required,number"`
}

func (u User) IsCraftsman() bool {
	return u.Craftsman != nil
}

// IsStaff mirrors AccessClaims.IsStaff: a moderator (or higher) or a craftsman.
func (u User) IsStaff() bool {
	return u.Role.IsModerator() || u.IsCraftsman()
}

// HasPassword reports whether the user can sign in with a password (OAuth-only
// users have none).
func (u User) HasPassword() bool {
	return u.Password != ""
}

// OAuthIdentity is who an OAuth provider says signed in.
type OAuthIdentity struct {
	Provider      OAuthProvider
	Subject       string // the provider's stable user ID
	Email         string
	EmailVerified bool
	Name          Name
	Picture       string
}

// ProfileUpdate is the part of the user that the user edits on their account
// page.
type ProfileUpdate struct {
	Name  Name   `formfield:"name" validate:"required"`
	Phone string `formfield:"phone" conform:"num" validate:"omitempty,min=8,max=15"`
}

// PasswordChange is a request to change (or, for OAuth-only users, set) a
// password.
type PasswordChange struct {
	CurrentPassword string `formfield:"current_password"`
	Password        string `formfield:"password" validate:"required,min=8,max=64,not_blank"`
	ConfirmPassword string `formfield:"cpassword" validate:"eqfield=Password"`
}
