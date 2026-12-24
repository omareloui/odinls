package handler

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

const (
	googleStateCookieName = "oauth_google"
	// googleStateCookiePath scopes the state cookie to the OAuth routes.
	googleStateCookiePath = "/auth/google"
	oauthStateTTL         = 10 * time.Minute
)

// oauthState is what the sign-in start remembers for the callback, in a
// short-lived cookie: the CSRF state, the PKCE verifier and where to land.
type oauthState struct {
	State    string `json:"s"`
	Verifier string `json:"v"`
	Next     string `json:"n,omitempty"`
}

func (h *handler) GoogleSignIn(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if h.cfg.Google == nil {
		return responder.NotFound()
	}

	st := oauthState{
		State:    randomToken(),
		Verifier: h.cfg.Google.NewVerifier(),
		Next:     safeNext(r.URL.Query().Get("next")),
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return responder.Error(err)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     googleStateCookieName,
		Value:    base64.RawURLEncoding.EncodeToString(raw),
		Path:     googleStateCookiePath,
		MaxAge:   int(oauthStateTTL.Seconds()),
		HttpOnly: true,
		Secure:   h.cfg.SecureCookies,
		// Lax, so the cookie comes back on Google's top-level redirect.
		SameSite: http.SameSiteLaxMode,
	})

	return seeOther(w, h.cfg.Google.AuthCodeURL(st.State, st.Verifier))
}

func (h *handler) GoogleCallback(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	if h.cfg.Google == nil {
		return responder.NotFound()
	}
	l := logger.FromCtx(r.Context())

	st, ok := readOAuthState(r)
	// The state is single use.
	http.SetCookie(w, &http.Cookie{
		Name:     googleStateCookieName,
		Value:    "",
		Path:     googleStateCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cfg.SecureCookies,
		SameSite: http.SameSiteLaxMode,
	})

	q := r.URL.Query()
	if !ok || subtle.ConstantTimeCompare([]byte(st.State), []byte(q.Get("state"))) != 1 {
		l.Warn("google sign-in: missing or mismatched state")
		return h.oauthFailed(st.Next, "Your Google sign-in expired or was interrupted. Please try again.")
	}
	if e := q.Get("error"); e != "" {
		l.Info("google sign-in: provider returned an error", zap.String("error", e))
		return h.oauthFailed(st.Next, "Google sign-in was canceled.")
	}
	code := q.Get("code")
	if code == "" {
		return h.oauthFailed(st.Next, "Google sign-in failed. Please try again.")
	}

	identity, err := h.cfg.Google.Identify(r.Context(), code, st.Verifier)
	if err != nil {
		l.Error("google sign-in: identifying the user", zap.Error(err))
		return h.oauthFailed(st.Next, "We couldn't reach Google to sign you in. Please try again.")
	}

	var usr *user.User
	err = h.withinTx(r.Context(), func(ctx context.Context) error {
		var err error
		if usr, err = h.app.UserService.SignInWithOAuth(ctx, identity); err != nil {
			return err
		}
		// Ensured lazily too (account pages, checkout): a failure here
		// mustn't fail the sign-in.
		if _, err := h.app.ClientService.EnsureClientForUser(ctx, usr); err != nil {
			l.Error("google sign-in: ensuring the client", zap.String("user_id", usr.ID), zap.Error(err))
		}
		return nil
	})
	switch {
	case errors.Is(err, user.ErrOAuthEmailUnverified):
		return h.oauthFailed(st.Next, "Your Google account's email isn't verified, so it can't be used to sign in.")
	case errors.Is(err, user.ErrOAuthEmailTaken):
		return h.oauthFailed(st.Next, "An account with this email already exists. Sign in with your username or email and password.")
	case err != nil:
		l.Error("google sign-in: signing in the user", zap.Error(err))
		return h.oauthFailed(st.Next, "Google sign-in failed. Please try again.")
	}

	if err := h.signIn(w, usr); err != nil {
		return responder.Error(err)
	}

	next := st.Next
	if next == "" {
		next = landingPathFor(usr)
	}
	return seeOther(w, next)
}

// seeOther redirects a regular navigation to url with a 303.
func seeOther(w http.ResponseWriter, url string) (templ.Component, error) {
	w.Header().Set("Location", url)
	return templ.NopComponent, errs.NewRespError(http.StatusSeeOther, "")
}

// oauthFailed shows the sign-in page with msg.
func (h *handler) oauthFailed(next, msg string) (templ.Component, error) {
	fd := new(views.LoginFormData)
	h.fm.MapToForm(new(user.User), nil, fd)
	return responder.OK(responder.WithComponent(views.Login(fd, h.authOpts(next, msg))))
}

func readOAuthState(r *http.Request) (oauthState, bool) {
	var st oauthState
	c, err := r.Cookie(googleStateCookieName)
	if err != nil {
		return st, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || json.Unmarshal(raw, &st) != nil || st.State == "" || st.Verifier == "" {
		return oauthState{}, false
	}
	st.Next = safeNext(st.Next)
	return st, true
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
