package handler

import (
	"errors"
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/former"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

// Email verification and password reset: the links in those emails land
// here. Holding a link's token is the authorization.

func (h *handler) VerifyEmail(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	_, err := h.app.UserService.VerifyEmail(r.Context(), r.URL.Query().Get("token"))
	switch {
	case err == nil:
		return responder.OK(responder.WithComponent(views.VerifyEmailResult(claims, true)))
	case errors.Is(err, user.ErrInvalidToken):
		return responder.OK(responder.WithComponent(views.VerifyEmailResult(claims, false)))
	default:
		return responder.Error(err)
	}
}

func (h *handler) ResendVerification(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	actor := actorFromClaims(claims)
	usr, err := h.app.UserService.GetUser(r.Context(), actor, claims.ID)
	if err != nil {
		return responder.Error(err)
	}

	err = h.app.UserService.RequestEmailVerification(r.Context(), actor)
	switch {
	case err == nil:
		notice := "Sent. Check your inbox for the confirmation link."
		return responder.OK(responder.WithComponent(views.EmailStatus(usr.Email, usr.EmailVerified, notice, false)))
	case errors.Is(err, user.ErrTokenCooldown):
		return responder.UnprocessableEntity(responder.WithComponent(views.EmailStatus(usr.Email, usr.EmailVerified, err.Error(), true)))
	default:
		return responder.Error(err)
	}
}

func (h *handler) GetForgotPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	return responder.OK(responder.WithComponent(views.ForgotPassword()))
}

func (h *handler) ForgotPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	email := r.FormValue("email")
	if err := h.app.UserService.RequestPasswordReset(r.Context(), email); err != nil {
		// Still the same answer: whether the email has an account isn't
		// for the form to tell.
		logger.FromCtx(r.Context()).Error("asking for a password reset", zap.Error(err))
	}
	return responder.OK(responder.WithComponent(views.ForgotPasswordForm(email, true)))
}

func (h *handler) GetResetPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	// The token is in the page (the form posts it back); don't leak it to
	// other sites through the Referer.
	w.Header().Set("Referrer-Policy", "no-referrer")

	token := r.URL.Query().Get("token")
	err := h.app.UserService.CheckPasswordResetToken(r.Context(), token)
	switch {
	case err == nil:
		return responder.OK(responder.WithComponent(views.ResetPassword(token, new(views.ResetPasswordFormData))))
	case errors.Is(err, user.ErrInvalidToken):
		return responder.OK(responder.WithComponent(views.ResetLinkInvalidPage()))
	default:
		return responder.Error(err)
	}
}

func (h *handler) ResetPassword(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	reset := new(user.PasswordReset)
	if err := former.Populate(r, reset); err != nil {
		return responder.BadRequest()
	}
	token := r.FormValue("token")

	usr, err := h.app.UserService.ResetPassword(r.Context(), token, reset)
	if err != nil {
		if errors.Is(err, user.ErrInvalidToken) {
			return responder.UnprocessableEntity(responder.WithComponent(views.ResetLinkInvalid()))
		}
		fd := new(views.ResetPasswordFormData)
		h.fm.MapToForm(reset, err, fd)
		// Never echo passwords back.
		fd.Password.Value, fd.ConfirmPassword.Value = "", ""
		return responder.Error(err, responder.WithComponentIfValidationErr(views.ResetPasswordForm(token, fd)))
	}

	logger.FromCtx(r.Context()).Info("reset the password", zap.String("user_id", usr.ID))
	return responder.OK(responder.WithComponent(views.ResetPasswordDone()))
}
