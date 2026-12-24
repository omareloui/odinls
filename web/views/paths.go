package views

import (
	"strings"

	"github.com/a-h/templ"
)

// DashboardRoot is the prefix every staff route lives under.
const DashboardRoot = "/dashboard"

// DashPath joins parts under the dashboard root, e.g.
// DashPath("orders", id, "edit") → "/dashboard/orders/<id>/edit".
func DashPath(parts ...string) string {
	if len(parts) == 0 {
		return DashboardRoot
	}
	return DashboardRoot + "/" + strings.Join(parts, "/")
}

// DashURL is DashPath as a templ.SafeURL, for href attributes.
func DashURL(parts ...string) templ.SafeURL {
	return templ.SafeURL(DashPath(parts...))
}

// SiteName is the store's name, as shown to customers.
const SiteName = siteName

// Pages reached from email links (and the forms that send them).
const (
	VerifyEmailPath    = "/verify-email"
	ForgotPasswordPath = "/forgot-password"
	ResetPasswordPath  = "/reset-password"
)
