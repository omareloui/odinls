package handler

import (
	"net/http"

	"github.com/a-h/templ"
	"github.com/omareloui/former"
	"github.com/omareloui/odinls/internal/api/responder"
	"github.com/omareloui/odinls/internal/application/core/settings"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

func (h *handler) GetSettings(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())
	// The settings are public, but editing them is for admins.
	if claims == nil || !claims.Role.IsAdmin() {
		return responder.Forbidden()
	}

	st, err := h.app.SettingsService.GetStoreSettings(r.Context(), claims)
	if err != nil {
		return responder.Error(err)
	}

	fd := new(views.SettingsFormData)
	h.fm.MapToForm(st, nil, fd)
	return responder.OK(responder.WithComponent(views.SettingsPage(claims, fd)))
}

func (h *handler) EditSettings(w http.ResponseWriter, r *http.Request) (templ.Component, error) {
	claims := getClaims(r.Context())

	st := new(settings.StoreSettings)
	if err := former.Populate(r, st); err != nil {
		return responder.BadRequest()
	}

	saved, err := h.app.SettingsService.UpdateStoreSettings(r.Context(), claims, st)
	if err != nil {
		fd := new(views.SettingsFormData)
		h.fm.MapToForm(st, err, fd)
		return responder.Error(err, responder.WithComponentIfValidationErr(views.SettingsForm(fd, false)))
	}

	fd := new(views.SettingsFormData)
	h.fm.MapToForm(saved, nil, fd)
	return responder.OK(responder.WithComponent(views.SettingsForm(fd, true)))
}

func (h *handler) StoreContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var st settings.StoreSettings
		if s, err := h.app.SettingsService.GetStoreSettings(r.Context(), nil); err != nil {
			logger.FromCtx(r.Context()).Error("loading the store settings", zap.Error(err))
		} else {
			st = *s
		}
		if st.SiteURL == "" {
			st.SiteURL = requestBaseURL(r)
		}
		next.ServeHTTP(w, r.WithContext(settings.WithContext(r.Context(), st)))
	})
}

// requestBaseURL is the scheme and host the request came in on.
func requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
