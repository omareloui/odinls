package router

import (
	"errors"
	"net/http"

	"github.com/a-h/templ"
	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/api/middleware"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/logger"
	"github.com/omareloui/odinls/web/views"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type process func(w http.ResponseWriter, r *http.Request) (templ.Component, error)

func (fn process) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l := logger.FromCtx(r.Context())
	defer func() {
		if p := recover(); p != nil {
			// Log at fatal level, but re-panic instead of os.Exit so the
			// Recoverer middleware can respond with a 500 and keep serving.
			l.WithOptions(zap.WithFatalHook(repanicHook{p})).
				Fatal("panicked", zap.Any("message", p), zap.Stack("stack"))
		}
	}()

	comp, err := fn(w, r)
	code := http.StatusOK

	if err != nil {
		code = getHTTPError(err).Code
		if comp == nil {
			comp = errorPage(r, code)
		}
	}

	if err != nil && comp == nil {
		errorResponse(l, w, err)
		return
	}

	if comp != nil {
		w.Header().Set("Content-Type", "text/html")
	}
	w.WriteHeader(code)

	if comp != nil {
		if err = comp.Render(r.Context(), w); err != nil {
			l.Error("rendering the component")
			errorResponse(l, w, err)
			return
		}
	}
}

// errorPage returns a full error page for the given status on regular or
// boosted navigations, or nil when there's no page for it or the request is a
// partial htmx swap (which must not get a layout).
func errorPage(r *http.Request, code int) templ.Component {
	if middleware.IsPartialHXRequest(r) {
		return nil
	}

	switch code {
	case http.StatusUnauthorized:
		next := r.URL.RequestURI()
		if r.URL.Path == "/unauthorized" {
			next = ""
		}
		return views.UnauthorizedPage(next)
	case http.StatusForbidden:
		claims, _ := r.Context().Value(middleware.AccessClaimsCtxKey{}).(*jwtadapter.AccessClaims)
		return views.ForbiddenPage(claims)
	case http.StatusNotFound:
		claims, _ := r.Context().Value(middleware.AccessClaimsCtxKey{}).(*jwtadapter.AccessClaims)
		return views.NotFoundPage(claims)
	}
	return nil
}

// repanicHook is a zap fatal hook that re-panics with the original value
// instead of exiting the process.
type repanicHook struct{ value any }

func (h repanicHook) OnWrite(*zapcore.CheckedEntry, []zapcore.Field) {
	panic(h.value)
}

func errorResponse(l *zap.Logger, w http.ResponseWriter, err error) {
	httpErr := getHTTPError(err)

	l.Error("server error", zap.Error(httpErr),
		zap.String("message", httpErr.Message),
		zap.Int("status_code", httpErr.Code),
	)

	w.Header().Set("Content-Type", "text/plain")
	http.Error(w, httpErr.Message, httpErr.Code)
}

func getHTTPError(err error) *errs.RespError {
	var httperr *errs.RespError
	if !errors.As(err, &httperr) {
		httperr = errs.NewRespError(http.StatusInternalServerError, err.Error())
	}
	return httperr
}
