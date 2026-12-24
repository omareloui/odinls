package client

import (
	"time"

	"github.com/omareloui/odinls/internal/application/core/shipping"
	"github.com/omareloui/odinls/internal/application/core/user"
)

type Client struct {
	ID     string `json:"id" formfield:"-"`
	UserID string `json:"user_id" formfield:"-"`

	Name               string      `json:"name" formfield:"name" conform:"title,trim" validate:"required,min=3,max=255,not_blank"`
	Notes              string      `json:"notes" formfield:"notes" conform:"trim"`
	ContactInfo        ContactInfo `json:"contact_info" formfield:"contact_info"`
	WholesaleAsDefault bool        `json:"wholesale_as_default" formfield:"wholesale_as_default" validate:"boolean"`

	// Addresses are the customer's saved shipping addresses. They're managed
	// with the address methods only (omitempty keeps whole-client updates
	// from wiping them).
	Addresses []Address `json:"addresses" formfield:"-" validate:"-"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	User *user.User `json:"user" formfield:"-"`
}

type ContactInfo struct {
	PhoneNumbers map[string]string `json:"phone_number" formfield:"phone_number" conform:"num" validate:"dive,keys,required,min=3,max=255,not_blank,endkeys,required,min=3,max=255,not_blank"`
	Emails       map[string]string `json:"emails" formfield:"emails" conform:"email" validate:"dive,keys,required,min=3,max=255,not_blank,endkeys,required,email"`
	Links        map[string]string `json:"links" formfield:"links" conform:"trim" validate:"dive,keys,required,min=3,max=255,not_blank,min=3,max=255,endkeys,required,http_url"`
	Locations    map[string]string `json:"locations" formfield:"locations" conform:"trim" validate:"dive,keys,required,min=3,max=255,not_blank,endkeys,required"`
}

func (c Client) HasContactInfo() bool {
	return len(c.ContactInfo.Emails) > 0 ||
		len(c.ContactInfo.Locations) > 0 ||
		len(c.ContactInfo.Links) > 0 ||
		len(c.ContactInfo.PhoneNumbers) > 0
}

// Address is a saved shipping address.
type Address struct {
	ID          string               `json:"id" formfield:"-"`
	Label       string               `json:"label" formfield:"label" conform:"trim" validate:"max=64"`
	Governorate shipping.Governorate `json:"governorate" formfield:"governorate" conform:"trim,upper" validate:"required"`
	City        string               `json:"city" formfield:"city" conform:"trim" validate:"required,not_blank,max=100"`
	Street      string               `json:"street" formfield:"street" conform:"trim" validate:"required,not_blank,max=255"`
	Building    string               `json:"building" formfield:"building" conform:"trim" validate:"max=100"`
	Notes       string               `json:"notes" formfield:"notes" conform:"trim" validate:"max=500"`
	Phone       string               `json:"phone" formfield:"phone" conform:"num" validate:"required,min=8,max=15"`
	IsDefault   bool                 `json:"is_default" formfield:"is_default"`
}

// DefaultAddress returns the default address, if there's one.
func (c Client) DefaultAddress() (*Address, bool) {
	for i := range c.Addresses {
		if c.Addresses[i].IsDefault {
			return &c.Addresses[i], true
		}
	}
	return nil, false
}

// AddressByID returns the address with the given ID.
func (c Client) AddressByID(id string) (*Address, bool) {
	for i := range c.Addresses {
		if c.Addresses[i].ID == id {
			return &c.Addresses[i], true
		}
	}
	return nil, false
}
