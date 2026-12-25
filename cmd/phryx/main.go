package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"
	"github.com/joho/godotenv"
	"github.com/omareloui/formmap"
	"github.com/omareloui/phryx/config"
	"github.com/omareloui/phryx/internal/adapters/email"
	"github.com/omareloui/phryx/internal/adapters/imageproc"
	"github.com/omareloui/phryx/internal/adapters/oauth"
	"github.com/omareloui/phryx/internal/adapters/payments/fawry"
	"github.com/omareloui/phryx/internal/adapters/payments/paymob"
	"github.com/omareloui/phryx/internal/adapters/payments/stripe"
	"github.com/omareloui/phryx/internal/adapters/storage/local"
	"github.com/omareloui/phryx/internal/api/handler"
	"github.com/omareloui/phryx/internal/api/router"
	application "github.com/omareloui/phryx/internal/application/core"
	"github.com/omareloui/phryx/internal/application/core/payment"
	"github.com/omareloui/phryx/internal/ids"
	"github.com/omareloui/phryx/internal/interfaces"
	"github.com/omareloui/phryx/internal/logger"
	"github.com/omareloui/phryx/internal/notifications"
	repository "github.com/omareloui/phryx/internal/repositories"
	sqlrepo "github.com/omareloui/phryx/internal/repositories/sql"
	"github.com/omareloui/phryx/internal/repositories/sql/sqldb"
	"github.com/omareloui/phryx/internal/repositories/sql/sqlite"
	"github.com/omareloui/phryx/internal/sanitizer/conformadaptor"
	"go.uber.org/zap"
)

func init() {
	// A missing .env is fine when the variables come from the environment
	// (e.g. docker compose env_file).
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		l := logger.Get()
		l.Fatal("Error loading .env file", zap.Error(err))
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := openDB(ctx)
	if err != nil {
		logger.Get().Fatal("Error opening the database", zap.Error(err))
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Println("Closing the database:", err)
		}
	}()
	repo := sqlrepo.NewRepository(db)

	uploadDir := config.GetUploadDir()
	storage, err := local.New(uploadDir, router.UploadsPrefix)
	if err != nil {
		l := logger.Get()
		l.Fatal("Error creating the upload storage", zap.Error(err))
	}

	privateFiles, err := local.New(config.GetPrivateUploadDir(), "")
	if err != nil {
		l := logger.Get()
		l.Fatal("Error creating the private upload storage", zap.Error(err))
	}

	validator := formmap.NewValidator()
	sanitizer := conformadaptor.NewSanitizer()

	app := application.NewApplication(repo, db, validator, sanitizer, storage, imageproc.New(), privateFiles, application.Options{
		CustomMinDepositPercent: config.GetCustomMinDepositPercent(),
		Payments:                paymentOptions(),
	})

	_ = validator.RegisterValidation("not_blank", validators.NotBlank)
	_ = validator.RegisterValidation("alphanum_with_underscore", IsAlphaNumWithUnderScore)
	_ = validator.RegisterValidation("ulid", ids.Validate)

	mailer := notifications.New(newNotifier(), app.SettingsService, notifications.Config{
		AdminEmails: config.GetAdminNotifyEmails(),
		BaseURL:     config.GetPublicBaseURL(),
	})
	app.Events.Subscribe(mailer.Handle)

	hcfg := handler.Config{
		UploadMaxBytes: config.GetUploadMaxBytes(),
		SecureCookies:  strings.HasPrefix(config.GetPublicBaseURL(), "https://"),
	}
	if g := config.GetGoogleOAuth(); g.Enabled() {
		hcfg.Google = oauth.NewGoogle(g.ClientID, g.ClientSecret, g.RedirectURL)
	} else {
		log.Println("Sign in with Google is off (set GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET and PUBLIC_BASE_URL)")
	}
	h := handler.New(app, hcfg)

	port := config.GetApplicationPort()

	srv := http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: router.New(h, uploadDir),
	}

	sweeperDone := sweepExpiredTokens(ctx, repo, time.Hour)

	go func() {
		log.Printf("Starting to listen on http://localhost:%d\n", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalln(err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Println("Shutting the server down:", err)
	}
	// After the server: requests in flight may still queue emails.
	if err := mailer.Close(shutdownCtx); err != nil {
		log.Println("Some emails weren't sent:", err)
	}
	<-sweeperDone
}

// openDB opens the DB_DRIVER database at DATA_SOURCE and applies the
// pending migrations.
func openDB(ctx context.Context) (*sqldb.DB, error) {
	switch driver := config.GetDBDriver(); driver {
	case "sqlite":
		path := strings.TrimPrefix(config.GetDataSource(), "file:")
		if strings.Contains(path, "://") || strings.ContainsAny(path, "?#") {
			return nil, fmt.Errorf("DATA_SOURCE must be a sqlite file path, e.g. ./data/phryx.db, not a URL")
		}
		if path != ":memory:" {
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				return nil, fmt.Errorf("create the database directory: %w", err)
			}
		}
		if os.Getenv("DATA_SOURCE") == "" {
			if err := renameLegacyDB(legacyDataSource, path); err != nil {
				return nil, err
			}
		}
		return sqlite.Open(ctx, path, config.GetDBQueryTimeout())
	default:
		return nil, fmt.Errorf("unsupported DB_DRIVER %q (supported: sqlite)", driver)
	}
}

// legacyDataSource is the default database file from before the rename to
// Phryx.
const legacyDataSource = "./data/odinls.db"

// renameLegacyDB moves the database at from (with its -wal and -shm files)
// to to, once: only when to doesn't exist yet and from does.
func renameLegacyDB(from, to string) error {
	if _, err := os.Stat(to); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(from); err != nil {
		return nil
	}
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if err := os.Rename(from+suffix, to+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("rename the database %s to %s: %w", from+suffix, to+suffix, err)
		}
	}
	log.Printf("Renamed the database %s to %s", from, to)
	return nil
}

// tokenSweeper is the repository method that drops expired user tokens.
type tokenSweeper interface {
	DeleteExpiredUserTokens(ctx context.Context) (int64, error)
}

// sweepExpiredTokens deletes the expired email verification and password
// reset tokens every interval until ctx is done; the returned channel closes
// then. Reads already ignore expired tokens, so this only keeps the table
// small.
func sweepExpiredTokens(ctx context.Context, repo repository.Repository, interval time.Duration) <-chan struct{} {
	done := make(chan struct{})
	s, ok := repo.(tokenSweeper)
	if !ok {
		close(done)
		return done
	}
	sweep := func() {
		n, err := s.DeleteExpiredUserTokens(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			logger.Get().Error("Sweeping expired user tokens", zap.Error(err))
		case n > 0:
			logger.Get().Info("Swept expired user tokens", zap.Int64("count", n))
		}
	}
	go func() {
		defer close(done)
		sweep()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				sweep()
			}
		}
	}()
	return done
}

// paymentOptions builds the online payment gateways PAYMENTS_ENABLED lists
// and has keys for.
func paymentOptions() application.PaymentOptions {
	cfg := config.GetPayments()
	opts := application.PaymentOptions{
		Gateways: map[payment.ProviderEnum]interfaces.PaymentGateway{},
		Sandbox:  cfg.Sandbox,
		BaseURL:  config.GetPublicBaseURL(),
	}
	missing := func(name, keys string) {
		log.Printf("Payments with %s are off (set %s)\n", name, keys)
	}
	if cfg.IsEnabled("paymob") {
		pc := paymob.Config{
			SecretKey: cfg.PaymobSecretKey, PublicKey: cfg.PaymobPublicKey,
			HMACSecret: cfg.PaymobHMACSecret, IntegrationIDs: cfg.PaymobIntegrationIDs,
			BaseURL: cfg.PaymobBaseURL,
		}
		if pc.Enabled() {
			opts.Gateways[payment.ProviderPaymob] = paymob.New(pc)
		} else {
			missing("Paymob", "PAYMOB_SECRET_KEY, PAYMOB_PUBLIC_KEY, PAYMOB_HMAC_SECRET and PAYMOB_INTEGRATION_IDS")
		}
	}
	if cfg.IsEnabled("fawry") {
		fc := fawry.Config{MerchantCode: cfg.FawryMerchantCode, SecureKey: cfg.FawrySecureKey, Sandbox: cfg.Sandbox}
		if fc.Enabled() {
			opts.Gateways[payment.ProviderFawry] = fawry.New(fc)
		} else {
			missing("Fawry", "FAWRY_MERCHANT_CODE and FAWRY_SECURE_KEY")
		}
	}
	if cfg.IsEnabled("stripe") {
		sc := stripe.Config{SecretKey: cfg.StripeSecretKey, WebhookSecret: cfg.StripeWebhookSecret}
		if sc.Enabled() {
			if cfg.Sandbox != strings.HasPrefix(sc.SecretKey, "sk_test_") {
				log.Println("Warning: STRIPE_SECRET_KEY doesn't match PAYMENTS_SANDBOX (test keys start with sk_test_)")
			}
			opts.Gateways[payment.ProviderStripe] = stripe.New(sc)
		} else {
			missing("Stripe", "STRIPE_SECRET_KEY and STRIPE_WEBHOOK_SECRET")
		}
	}
	if len(opts.Gateways) == 0 {
		log.Println("Online payments are off (set PAYMENTS_ENABLED and the provider's keys)")
	} else if opts.BaseURL == "" {
		log.Println("Online payments need the site URL (store settings) or PUBLIC_BASE_URL")
	}
	return opts
}

// newNotifier sends email over SMTP, or only logs it when SMTP isn't
// configured.
func newNotifier() interfaces.Notifier {
	cfg := config.GetSMTP()
	if !cfg.Enabled() {
		log.Println("Email is off, emails are only logged (set SMTP_HOST and MAIL_FROM)")
		return email.LogNotifier{}
	}
	n, err := email.NewSMTP(email.SMTPConfig{
		Host: cfg.Host, Port: cfg.Port,
		Username: cfg.Username, Password: cfg.Password,
		From: cfg.From,
	})
	if err != nil {
		logger.Get().Fatal("Error configuring email", zap.Error(err))
	}
	return n
}

func IsAlphaNumWithUnderScore(fl validator.FieldLevel) bool {
	re := regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	field := fl.Field()
	return re.Match([]byte(field.String()))
}
