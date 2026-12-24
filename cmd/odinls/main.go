package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"
	"github.com/joho/godotenv"
	"github.com/omareloui/formmap"
	"github.com/omareloui/odinls/config"
	"github.com/omareloui/odinls/internal/adapters/imageproc"
	"github.com/omareloui/odinls/internal/adapters/oauth"
	"github.com/omareloui/odinls/internal/adapters/storage/local"
	"github.com/omareloui/odinls/internal/api/handler"
	"github.com/omareloui/odinls/internal/api/router"
	application "github.com/omareloui/odinls/internal/application/core"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/internal/repositories/mongo"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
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
	repo, err := mongo.NewRepository(
		config.GetDataSource(),
		config.GetMongoDatabaseName(),
		config.GetMongoQueryTimeout(),
	)
	if err != nil {
		l := logger.Get()
		l.Fatal("Error creating repository", zap.Error(err))
	}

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

	app := application.NewApplication(repo, validator, sanitizer, storage, imageproc.New(), privateFiles)

	_ = validator.RegisterValidation("not_blank", validators.NotBlank)
	_ = validator.RegisterValidation("alphanum_with_underscore", IsAlphaNumWithUnderScore)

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

	log.Printf("Starting to listen on http://localhost:%d\n", port)
	log.Fatalln(srv.ListenAndServe())
}

func IsAlphaNumWithUnderScore(fl validator.FieldLevel) bool {
	re := regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	field := fl.Field()
	return re.Match([]byte(field.String()))
}
