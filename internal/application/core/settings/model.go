package settings

import (
	"fmt"
	"strings"
	"time"
)

// StoreDocID is the id of the single store settings document.
const StoreDocID = "store"

// StoreSettings are the storefront's public details (contact, socials, site
// URL), editable by admins from the dashboard. Every field is optional; the
// storefront hides what's empty.
type StoreSettings struct {
	ID string `json:"-" formfield:"-" bson:"_id,omitempty"`

	// WhatsApp is the WhatsApp number in international format, digits only
	// (e.g. 201001234567).
	WhatsApp  string `json:"whatsapp" formfield:"whatsapp" bson:"whatsapp,omitempty" conform:"num" validate:"omitempty,numeric,min=8,max=15"`
	Email     string `json:"email" formfield:"email" bson:"email,omitempty" conform:"trim,lower" validate:"omitempty,email,max=255"`
	Instagram string `json:"instagram" formfield:"instagram" bson:"instagram,omitempty" conform:"trim" validate:"omitempty,http_url,max=255"`
	Facebook  string `json:"facebook" formfield:"facebook" bson:"facebook,omitempty" conform:"trim" validate:"omitempty,http_url,max=255"`
	Address   string `json:"address" formfield:"address" bson:"address,omitempty" conform:"trim" validate:"max=500"`
	MapsURL   string `json:"maps_url" formfield:"maps_url" bson:"maps_url,omitempty" conform:"trim" validate:"omitempty,http_url,max=1000"`

	// SiteURL is the storefront's public base URL (e.g.
	// https://odinleather.com), used for canonical links, OpenGraph and the
	// sitemap. When empty, the request's host is used.
	SiteURL string `json:"site_url" formfield:"site_url" bson:"site_url,omitempty" conform:"trim" validate:"omitempty,http_url,max=255"`

	// PickupEnabled offers free pickup from the atelier at checkout. It
	// needs Address to be set.
	PickupEnabled bool `json:"pickup_enabled" formfield:"pickup_enabled" bson:"pickup_enabled"`

	// Manual transfer details shown to customers who owe a deposit.

	// InstaPay is the InstaPay address (e.g. odin@instapay) or number.
	InstaPay string `json:"instapay" formfield:"instapay" bson:"instapay,omitempty" conform:"trim" validate:"max=100"`
	// VodafoneCash is the Vodafone Cash wallet number, digits only.
	VodafoneCash string `json:"vodafone_cash" formfield:"vodafone_cash" bson:"vodafone_cash,omitempty" conform:"num" validate:"omitempty,numeric,min=8,max=15"`

	UpdatedAt time.Time `json:"updated_at" formfield:"-" bson:"updated_at"`
}

// WhatsAppURL is the wa.me chat link, or "" when no number is set.
func (s StoreSettings) WhatsAppURL() string {
	if s.WhatsApp == "" {
		return ""
	}
	return "https://wa.me/" + s.WhatsApp
}

// WhatsAppDisplay is the number formatted for display, e.g. "+201001234567".
func (s StoreSettings) WhatsAppDisplay() string {
	if s.WhatsApp == "" {
		return ""
	}
	return "+" + s.WhatsApp
}

// HasContact reports whether any contact detail is set.
func (s StoreSettings) HasContact() bool {
	return s.WhatsApp != "" || s.Email != "" || s.Address != ""
}

// HasSocials reports whether any social link is set.
func (s StoreSettings) HasSocials() bool {
	return s.Instagram != "" || s.Facebook != ""
}

// PickupAvailable reports whether customers can pick orders up from the
// atelier.
func (s StoreSettings) PickupAvailable() bool {
	return s.PickupEnabled && strings.TrimSpace(s.Address) != ""
}

// HasTransferDetails reports whether any manual transfer method is set.
func (s StoreSettings) HasTransferDetails() bool {
	return s.InstaPay != "" || s.VodafoneCash != ""
}

// AbsURL joins path onto SiteURL.
func (s StoreSettings) AbsURL(path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return fmt.Sprintf("%s%s", strings.TrimRight(s.SiteURL, "/"), path)
}
