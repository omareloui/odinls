package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
)

const (
	AccessClaimsCookieName  = "access_claims"
	RefreshClaimsCookieName = "refresh_claims"
)

type (
	AccessClaimsCtxKey  struct{}
	RefreshClaimsCtxKey struct{}
)

func Auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var claims *jwtadapter.AccessClaims

		accessCookie, err := r.Cookie(AccessClaimsCookieName)
		if !errors.Is(err, http.ErrNoCookie) {
			accessClaims, err := jwtadapter.ParseAccessClaims(accessCookie.Value)
			if err == nil {
				claims = accessClaims
			}
		}

		if claims != nil {
			ctx := context.WithValue(r.Context(), AccessClaimsCtxKey{}, claims)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		refreshCookie, err := r.Cookie(RefreshClaimsCookieName)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}

		currPath := r.URL.Path
		if currPath != "/refresh-tokens" {
			queries := r.URL.Query()
			next := queries.Get("next")
			if next == "" {
				next = r.URL.RequestURI()
			}
			path := fmt.Sprintf("/refresh-tokens?next=%s", url.QueryEscape(next))
			http.Redirect(w, r, path, http.StatusTemporaryRedirect)
			return
		} else {
			refreshClaims, err := jwtadapter.ParseRefreshClaims(refreshCookie.Value)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			ctx := context.WithValue(r.Context(), RefreshClaimsCtxKey{}, refreshClaims)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
	})
}

func Protected(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if accessClaims := r.Context().Value(AccessClaimsCtxKey{}); accessClaims == nil {
			l := logger.FromCtx(r.Context())

			l.Error("trying to access protected route", zap.String("path", r.URL.Path))

			// htmx swaps 401 bodies into the target, so a full page only fits
			// regular (or boosted) navigations.
			if IsPartialHXRequest(r) {
				httperr := errs.NewRespError(http.StatusUnauthorized, "")
				w.Header().Set("Content-Type", "text/html")
				http.Error(w, httperr.Message, httperr.Code)
				return
			}

			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusUnauthorized)
			if err := views.UnauthorizedPage(r.URL.RequestURI()).Render(r.Context(), w); err != nil {
				l.Error("rendering unauthorized page", zap.Error(err))
			}
			return
		}

		next.ServeHTTP(w, r)
	})
}

// Staff restricts a route to staff members (moderator+ or craftsman). Anonymous
// requests get the Protected treatment (401 + sign-in with next); signed-in
// non-staff users (customers) get a 403. Service-layer authorization still
// applies on top of this.
func Staff(next http.Handler) http.Handler {
	return Protected(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, _ := r.Context().Value(AccessClaimsCtxKey{}).(*jwtadapter.AccessClaims)
		if claims != nil && claims.IsStaff() {
			next.ServeHTTP(w, r)
			return
		}

		l := logger.FromCtx(r.Context())
		l.Error("non-staff trying to access a staff route", zap.String("path", r.URL.Path))

		httperr := errs.NewRespError(http.StatusForbidden, "")
		if IsPartialHXRequest(r) {
			w.Header().Set("Content-Type", "text/html")
			http.Error(w, httperr.Message, httperr.Code)
			return
		}

		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(httperr.Code)
		if err := views.ForbiddenPage(claims).Render(r.Context(), w); err != nil {
			l.Error("rendering forbidden page", zap.Error(err))
		}
	}))
}

func AlreadyAuthed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if accessClaims := r.Context().Value(AccessClaimsCtxKey{}); accessClaims != nil {
			l := logger.FromCtx(r.Context())
			l.Error("trying to access register or login page while logged", zap.String("path", r.URL.Path))

			if r.Header.Get("Hx-Request") == "true" {
				w.Header().Set("HX-Location", "/")
				return
			}

			httperr := errs.NewRespError(http.StatusUnauthorized, "")
			w.Header().Set("Content-Type", "text/html")
			http.Error(w, httperr.Message, httperr.Code)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// IsPartialHXRequest reports whether r is an htmx request that swaps a
// fragment into a target, as opposed to a regular or boosted navigation that
// expects a full page.
func IsPartialHXRequest(r *http.Request) bool {
	return r.Header.Get("Hx-Request") == "true" && r.Header.Get("Hx-Boosted") != "true"
}
