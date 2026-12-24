package handler

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/omareloui/former"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/middleware"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

type cookiePair struct {
	Access  *http.Cookie
	Refresh *http.Cookie
}

func (h *handler) GetLogin(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	fd := new(views.LoginFormData)
	h.fm.MapToForm(new(user.User), nil, fd)
	comp := views.Login(fd, h.authOpts(r.URL.Query().Get("next"), ""))
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) GetRegister(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	fd := new(views.RegisterFormData)
	h.fm.MapToForm(new(user.User), nil, fd)
	comp := views.Register(fd, h.authOpts(r.URL.Query().Get("next"), ""))
	return responder.OK(responder.WithComponent(comp))
}

// authOpts are the sign-in/register page options for a (raw) next path.
func (h *handler) authOpts(next, notice string) views.AuthOpts {
	return views.AuthOpts{Next: safeNext(next), Google: h.cfg.Google != nil, Notice: notice}
}

func (h *handler) Register(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	l := logger.FromCtx(r.Context())

	usr := new(user.User)
	err := former.Populate(r, usr)
	if err != nil {
		return responder.BadRequest()
	}
	next := safeNext(r.FormValue("next"))

	usrCp := *usr
	usr, err = h.app.UserService.CreateUser(r.Context(), usr)
	if err != nil {
		vfd := new(views.RegisterFormData)
		h.fm.MapToForm(&usrCp, err, vfd)
		vfd.Password.Value = ""
		vfd.ConfirmPassword.Value = ""
		compIfVarErr := views.RegisterForm(vfd, next)

		cfd := new(views.RegisterFormData)
		h.fm.MapToForm(&usrCp, nil, cfd)
		cfd.Email.Error = "Email or Username already exists, try another one"
		cfd.Username.Error = "Email or Username already exists, try another one"
		compIfAlreadyExists := views.RegisterForm(cfd, next)

		return responder.Error(err,
			responder.WithComponentIfValidationErr(compIfVarErr),
			responder.WithComponentIfErrIs(errs.ErrDocumentAlreadyExists, compIfAlreadyExists),
		)
	}

	l.Info("Created the user", zap.String("user_id", usr.ID))

	// The client is also ensured lazily (account pages, checkout), so a
	// failure here mustn't fail the sign-up.
	if _, err := h.app.ClientService.EnsureClientForUser(r.Context(), usr); err != nil {
		l.Error("creating the client for the new user", zap.String("user_id", usr.ID), zap.Error(err))
	}

	cookiesPair, err := h.newCookiesPairFromUser(usr)
	if err != nil {
		return responder.Error(err)
	}

	http.SetCookie(w, cookiesPair.Access)
	http.SetCookie(w, cookiesPair.Refresh)

	if next == "" {
		next = "/"
	}
	return responder.RedirectHX(w, responder.WithPath(next))
}

func (h *handler) RefreshTokens(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	next := safeNext(r.URL.Query().Get("next"))

	// A stale session (bad or expired refresh token, or one for a user that
	// no longer exists, e.g. an id from before the SQLite switch) signs out
	// and carries on anonymously, instead of erroring and bouncing back here
	// on every request.
	endSession := func() (templ.Component, error) {
		unsetCookie(w, middleware.AccessClaimsCookieName)
		unsetCookie(w, middleware.RefreshClaimsCookieName)
		return responder.Redirect(w, responder.WithPath(next))
	}

	claims := getRefreshClaims(r.Context())
	if claims == nil {
		return endSession()
	}

	usr, err := h.app.UserService.GetUserByID(r.Context(), claims.ID)
	if errors.Is(err, errs.ErrInvalidID) || errors.Is(err, errs.ErrDocumentNotFound) {
		return endSession()
	}
	if err != nil {
		return responder.Error(err)
	}

	cookiesPair, err := h.newCookiesPairFromUser(usr)
	if err != nil {
		return responder.Error(err)
	}

	http.SetCookie(w, cookiesPair.Refresh)
	http.SetCookie(w, cookiesPair.Access)

	return responder.Redirect(w, responder.WithPath(next))
}

func (h *handler) Login(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	var err error

	emailOrUsername := r.FormValue("email_or_username")
	password := r.FormValue("password")
	next := safeNext(r.FormValue("next"))
	inpUser := &user.User{Email: emailOrUsername, Password: password}

	usr, err := h.app.UserService.GetUserByEmailOrUsername(r.Context(), emailOrUsername)
	if err != nil {
		fd := new(views.LoginFormData)
		h.fm.MapToForm(inpUser, nil, fd)
		fd.Email.Error = "Invalid email or username"
		comp := views.LoginForm(fd, next)
		return responder.UnprocessableEntity(responder.WithComponent(comp))
	}

	// TODO: move this to the business logic
	err = bcrypt.CompareHashAndPassword([]byte(usr.Password), []byte(password))
	if err != nil {
		fd := new(views.LoginFormData)
		h.fm.MapToForm(inpUser, nil, fd)
		fd.Password.Error = "Invalid password"
		comp := views.LoginForm(fd, next)
		return responder.UnprocessableEntity(responder.WithComponent(comp))
	}

	cookiesPair, err := h.newCookiesPairFromUser(usr)
	if err != nil {
		return responder.Error(err)
	}

	http.SetCookie(w, cookiesPair.Refresh)
	http.SetCookie(w, cookiesPair.Access)

	if next == "" {
		next = landingPathFor(usr)
	}
	return responder.RedirectHX(w, responder.WithPath(next))
}

// landingPathFor is where a user lands after signing in without a next path:
// staff go to the dashboard, customers to the storefront.
func landingPathFor(usr *user.User) string {
	if usr.IsStaff() {
		return views.DashPath()
	}
	return "/"
}

// safeNext returns next if it's a local path (to avoid open redirects to other
// hosts), or an empty string otherwise.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return ""
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return ""
	}
	return next
}

func (h *handler) Logout(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	unsetCookie(w, middleware.AccessClaimsCookieName)
	unsetCookie(w, middleware.RefreshClaimsCookieName)

	return responder.RedirectHX(w, responder.WithPath("/"))
}

func (h *handler) newCookiesPairFromUser(usr *user.User) (*cookiePair, error) {
	tokens, err := jwtadapter.NewPair(usr)
	if err != nil {
		return nil, err
	}

	refreshCookie := newCookie(middleware.RefreshClaimsCookieName, tokens.Refresh.Encoded, tokens.Refresh.Expiration)
	accessCookie := newCookie(middleware.AccessClaimsCookieName, tokens.Access.Encoded, tokens.Access.Expiration)

	return &cookiePair{Refresh: refreshCookie, Access: accessCookie}, nil
}

// signIn sets the session cookies for usr.
func (h *handler) signIn(w http.ResponseWriter, usr *user.User) error {
	cookiesPair, err := h.newCookiesPairFromUser(usr)
	if err != nil {
		return err
	}
	http.SetCookie(w, cookiesPair.Refresh)
	http.SetCookie(w, cookiesPair.Access)
	return nil
}

func newCookie(name, value string, exp time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		HttpOnly: true,
		Expires:  exp,
		Path:     "/",
	}
}

func unsetCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		HttpOnly: true,
		Expires:  time.Unix(0, 0),
		Path:     "/",
	})
}
