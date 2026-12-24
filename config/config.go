package config

import (
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/mongo/options"
)

func GetApplicationPort() int {
	return getEnvironmentInt("PORT")
}

// GetDBDriver is the database engine (DB_DRIVER). Only "sqlite" for now.
func GetDBDriver() string {
	return strings.ToLower(getEnvironmentValueWithDefault("DB_DRIVER", "sqlite"))
}

// GetDataSource is where the database lives (DATA_SOURCE). For sqlite it's
// the database file path; the connection pragmas are added by the driver.
func GetDataSource() string {
	return getEnvironmentValueWithDefault("DATA_SOURCE", "./data/odinls.db")
}

// GetDBQueryTimeout bounds each statement and each transaction
// (DB_QUERY_TIMEOUT, seconds; 0 = no limit).
func GetDBQueryTimeout() time.Duration {
	return time.Duration(getEnvironmentIntWithDefault("DB_QUERY_TIMEOUT", 15)) * time.Second
}

func GetJwtSecret() []byte {
	return []byte(getEnvironmentValue("TOKEN_SECRET"))
}

func GetMongoDatabaseName() string {
	return getEnvironmentValue("MONGO_DB_NAME")
}

func GetMongoCred() options.Credential {
	return options.Credential{
		Username: getEnvironmentValue("MONGO_DB_USER"),
		Password: getEnvironmentValue("MONGO_DB_PASSWORD"),
	}
}

func GetLogLevel() int {
	return getEnvironmentIntWithDefault("LOG_LEVEL", 0)
}

// GetUploadDir is the directory uploaded files are stored under.
func GetUploadDir() string {
	return getEnvironmentValueWithDefault("UPLOAD_DIR", "./uploads")
}

// GetPrivateUploadDir is the directory private uploads (payment proofs) are
// stored under. It must not be served publicly.
func GetPrivateUploadDir() string {
	return getEnvironmentValueWithDefault("PRIVATE_UPLOAD_DIR", "./private-uploads")
}

// GetUploadMaxBytes is the max size of one uploaded file.
func GetUploadMaxBytes() int64 {
	return int64(getEnvironmentIntWithDefault("UPLOAD_MAX_MB", 10)) << 20
}

// GetCustomMinDepositPercent is the least deposit (percent of the price)
// personalized pieces and custom requests ask for.
func GetCustomMinDepositPercent() float64 {
	return float64(min(max(getEnvironmentIntWithDefault("CUSTOM_MIN_DEPOSIT_PERCENT", 50), 1), 100))
}

// GoogleOAuth is the Google sign-in client. Sign-in with Google is off when
// any of it is missing.
type GoogleOAuth struct {
	ClientID     string
	ClientSecret string
	// RedirectURL is the absolute callback URL.
	RedirectURL string
}

func (g GoogleOAuth) Enabled() bool {
	return g.ClientID != "" && g.ClientSecret != "" && g.RedirectURL != ""
}

// GoogleOAuthCallbackPath is the route Google redirects back to.
const GoogleOAuthCallbackPath = "/auth/google/callback"

func GetGoogleOAuth() GoogleOAuth {
	base := strings.TrimRight(GetPublicBaseURL(), "/")
	g := GoogleOAuth{
		ClientID:     getEnvironmentValueWithDefault("GOOGLE_CLIENT_ID", ""),
		ClientSecret: getEnvironmentValueWithDefault("GOOGLE_CLIENT_SECRET", ""),
	}
	if base != "" {
		g.RedirectURL = base + GoogleOAuthCallbackPath
	}
	return g
}

// GetPublicBaseURL is the site's public origin (e.g. https://example.com),
// used for absolute URLs given to third parties such as OAuth redirects.
func GetPublicBaseURL() string {
	return getEnvironmentValueWithDefault("PUBLIC_BASE_URL", "")
}

// SMTP is the outgoing mail server. Email is only logged, not sent, when
// Host is empty.
type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	// From is the sender, e.g. "Odin Leather <hello@example.com>".
	From string
}

func (s SMTP) Enabled() bool {
	return s.Host != ""
}

func GetSMTP() SMTP {
	return SMTP{
		Host:     getEnvironmentValueWithDefault("SMTP_HOST", ""),
		Port:     getEnvironmentIntWithDefault("SMTP_PORT", 587),
		Username: getEnvironmentValueWithDefault("SMTP_USER", ""),
		Password: getEnvironmentValueWithDefault("SMTP_PASSWORD", ""),
		From:     getEnvironmentValueWithDefault("MAIL_FROM", ""),
	}
}

// GetAdminNotifyEmails are the staff addresses that get new order, deposit
// proof and cancellation emails (comma-separated ADMIN_NOTIFY_EMAILS).
func GetAdminNotifyEmails() []string {
	var out []string
	for _, e := range strings.Split(getEnvironmentValueWithDefault("ADMIN_NOTIFY_EMAILS", ""), ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// Payments are the online payment gateways' settings. A provider is on
// when PAYMENTS_ENABLED lists it and its keys are set.
type Payments struct {
	// Enabled are the PAYMENTS_ENABLED providers, lowercase (e.g. paymob).
	Enabled []string
	// Sandbox runs the providers in test mode (Fawry's staging host; the
	// keys decide for Paymob and Stripe).
	Sandbox bool

	PaymobSecretKey      string
	PaymobPublicKey      string
	PaymobHMACSecret     string
	PaymobIntegrationIDs []int
	PaymobBaseURL        string

	FawryMerchantCode string
	FawrySecureKey    string

	StripeSecretKey     string
	StripeWebhookSecret string
}

// IsEnabled reports whether PAYMENTS_ENABLED lists provider.
func (p Payments) IsEnabled(provider string) bool {
	for _, e := range p.Enabled {
		if e == strings.ToLower(provider) {
			return true
		}
	}
	return false
}

func GetPayments() Payments {
	p := Payments{
		Sandbox:             getEnvironmentValueWithDefault("PAYMENTS_SANDBOX", "") == "true",
		PaymobSecretKey:     getEnvironmentValueWithDefault("PAYMOB_SECRET_KEY", ""),
		PaymobPublicKey:     getEnvironmentValueWithDefault("PAYMOB_PUBLIC_KEY", ""),
		PaymobHMACSecret:    getEnvironmentValueWithDefault("PAYMOB_HMAC_SECRET", ""),
		PaymobBaseURL:       getEnvironmentValueWithDefault("PAYMOB_BASE_URL", ""),
		FawryMerchantCode:   getEnvironmentValueWithDefault("FAWRY_MERCHANT_CODE", ""),
		FawrySecureKey:      getEnvironmentValueWithDefault("FAWRY_SECURE_KEY", ""),
		StripeSecretKey:     getEnvironmentValueWithDefault("STRIPE_SECRET_KEY", ""),
		StripeWebhookSecret: getEnvironmentValueWithDefault("STRIPE_WEBHOOK_SECRET", ""),
	}
	for _, e := range strings.Split(getEnvironmentValueWithDefault("PAYMENTS_ENABLED", ""), ",") {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			p.Enabled = append(p.Enabled, e)
		}
	}
	for _, id := range strings.Split(getEnvironmentValueWithDefault("PAYMOB_INTEGRATION_IDS", ""), ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(id)); err == nil && n > 0 {
			p.PaymobIntegrationIDs = append(p.PaymobIntegrationIDs, n)
		}
	}
	return p
}
