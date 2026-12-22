// Package oauth signs users in with third-party identity providers.
package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/omareloui/odinls/internal/application/core/user"
	"golang.org/x/oauth2"
)

const googleUserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"

// googleEndpoint is Google's OAuth 2.0 endpoint (as in oauth2/google, which
// isn't imported because it pulls in the GCP metadata client).
var googleEndpoint = oauth2.Endpoint{
	AuthURL:   "https://accounts.google.com/o/oauth2/auth",
	TokenURL:  "https://oauth2.googleapis.com/token",
	AuthStyle: oauth2.AuthStyleInParams,
}

var ErrUserInfo = errors.New("couldn't get the user info from the provider")

// Google is the "Sign in with Google" OpenID Connect flow (authorization code
// with PKCE).
type Google struct {
	cfg         *oauth2.Config
	userInfoURL string
}

// NewGoogle returns the Google provider. redirectURL is the absolute URL of
// the callback route, as registered in the Google Cloud console.
func NewGoogle(clientID, clientSecret, redirectURL string) *Google {
	return &Google{
		cfg: &oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURL:  redirectURL,
			Endpoint:     googleEndpoint,
			Scopes:       []string{"openid", "email", "profile"},
		},
		userInfoURL: googleUserInfoURL,
	}
}

// NewVerifier returns a new PKCE code verifier.
func (g *Google) NewVerifier() string {
	return oauth2.GenerateVerifier()
}

// AuthCodeURL is the Google consent page URL to send the user to.
func (g *Google) AuthCodeURL(state, verifier string) string {
	return g.cfg.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"),
	)
}

// Identify exchanges the callback's code for a token and returns who signed
// in.
func (g *Google) Identify(ctx context.Context, code, verifier string) (*user.OAuthIdentity, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	tok, err := g.cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("exchanging the code: %w", err)
	}

	resp, err := g.cfg.Client(ctx, tok).Get(g.userInfoURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUserInfo, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrUserInfo, resp.StatusCode)
	}

	var info struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		GivenName     string `json:"given_name"`
		FamilyName    string `json:"family_name"`
		Name          string `json:"name"`
		Picture       string `json:"picture"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUserInfo, err)
	}
	if info.Sub == "" {
		return nil, fmt.Errorf("%w: no subject", ErrUserInfo)
	}

	name := user.Name{First: info.GivenName, Last: info.FamilyName}
	if name.First == "" && name.Last == "" {
		name.First, name.Last, _ = strings.Cut(strings.TrimSpace(info.Name), " ")
	}

	return &user.OAuthIdentity{
		Provider:      user.Google,
		Subject:       info.Sub,
		Email:         info.Email,
		EmailVerified: info.EmailVerified,
		Name:          name,
		Picture:       info.Picture,
	}, nil
}
