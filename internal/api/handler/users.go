package handler

import (
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/former"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

func (h *handler) GetUsers(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	ctx := r.Context()
	l := logger.FromCtx(ctx)

	claims := getClaims(ctx)

	users, err := h.app.UserService.GetUsers(ctx, actorFromClaims(claims))
	if err != nil {
		return responder.Error(err)
	}

	l.Debug("rendering the users page...")
	comp := views.UserPage(claims, users)
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) GetUser(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	l := logger.FromCtx(r.Context())

	id := r.PathValue("id")
	usr, err := h.app.UserService.GetUser(r.Context(), actorFromClaims(getClaims(r.Context())), id)
	if err != nil {
		return responder.Error(err)
	}

	l.Debug("rendering the user component...")
	comp := views.User(usr)

	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) GetEditUser(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")
	usr, err := h.app.UserService.GetUser(r.Context(), actorFromClaims(getClaims(r.Context())), id)
	if err != nil {
		return responder.Error(err)
	}

	l := logger.FromCtx(r.Context())
	l.Debug("editing user", zap.Any("user", usr))

	fd := new(views.UserFormData)
	h.fm.MapToForm(usr, nil, fd)

	l.Debug("form data", zap.Any("form_data", fd))

	comp := views.EditUser(usr, fd, &views.EditUserOpts{WithCraftsmanInfo: usr.IsCraftsman()})
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) EditUser(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")

	usr := new(user.User)
	err := former.Populate(r, usr)
	if err != nil {
		return responder.Error(err)
	}

	usr.ID = id

	claims := getClaims(r.Context())
	updated, err := h.app.UserService.UpdateUserByID(r.Context(), actorFromClaims(claims), id, usr)
	if err != nil {
		opts := &views.EditUserOpts{WithCraftsmanInfo: usr.IsCraftsman()}

		vfd := new(views.UserFormData)
		h.fm.MapToForm(usr, err, vfd)
		vcomp := views.EditUser(usr, vfd, opts)

		cfd := new(views.UserFormData)
		h.fm.MapToForm(usr, nil, cfd)
		cfd.Email.Error = "Email or Username already exists, try another one"
		cfd.Username.Error = "Email or Username already exists, try another one"
		ccomp := views.EditUser(usr, cfd, opts)

		return responder.Error(err,
			responder.WithComponentIfValidationErr(vcomp),
			responder.WithComponentIfErrIs(errs.ErrDocumentAlreadyExists, ccomp))
	}

	if claims.ID == updated.ID {
		cookiesPair, err := h.newCookiesPairFromUser(updated)
		if err != nil {
			return responder.Error(err)
		}

		http.SetCookie(w, cookiesPair.Access)
		http.SetCookie(w, cookiesPair.Refresh)
	}

	comp := views.User(updated)
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) UnsetCraftsman(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	id := r.PathValue("id")

	claims := getClaims(r.Context())
	usr, err := h.app.UserService.UnsetCraftsmanByID(r.Context(), actorFromClaims(claims), id)
	if err != nil {
		return responder.Error(err)
	}

	if claims.ID == usr.ID {
		cookiesPair, err := h.newCookiesPairFromUser(usr)
		if err != nil {
			return responder.Error(err)
		}

		http.SetCookie(w, cookiesPair.Access)
		http.SetCookie(w, cookiesPair.Refresh)
	}

	comp := views.User(usr)
	return responder.OK(responder.WithComponent(comp))
}

func (h *handler) GetCraftsmanForm(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	comp := views.CraftsmanForm(nil)
	return responder.OK(responder.WithComponent(comp))
}
