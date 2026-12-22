package middleware

import (
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
)

// Recoverer recovers from panics in downstream handlers, logs them with the
// stack trace, and responds with a 500 instead of crashing the server.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}

			// http.ErrAbortHandler is used to intentionally abort a response;
			// net/http handles it silently, so let it through.
			if err, ok := p.(error); ok && errors.Is(err, http.ErrAbortHandler) {
				panic(p)
			}

			logger.FromCtx(r.Context()).Error("recovered from panic",
				zap.String("method", r.Method),
				zap.String("url", r.URL.RequestURI()),
				zap.String("panic", fmt.Sprint(p)),
				zap.ByteString("stack", debug.Stack()),
			)

			if r.Header.Get("Connection") != "Upgrade" {
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}
		}()

		next.ServeHTTP(w, r)
	})
}
