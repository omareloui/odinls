package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/application/core/user"
	"github.com/stretchr/testify/assert"
)

func TestStaff(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	tests := []struct {
		name    string
		claims  *jwtadapter.AccessClaims
		partial bool
		want    int
	}{
		{name: "anonymous", want: http.StatusUnauthorized},
		{name: "anonymous partial htmx", partial: true, want: http.StatusUnauthorized},
		{name: "customer", claims: &jwtadapter.AccessClaims{Role: user.NoAuthority}, want: http.StatusForbidden},
		{name: "customer partial htmx", claims: &jwtadapter.AccessClaims{Role: user.NoAuthority}, partial: true, want: http.StatusForbidden},
		{name: "craftsman", claims: &jwtadapter.AccessClaims{Role: user.NoAuthority, Craftsman: &user.Craftsman{}}, want: http.StatusOK},
		{name: "moderator", claims: &jwtadapter.AccessClaims{Role: user.Moderator}, want: http.StatusOK},
		{name: "admin", claims: &jwtadapter.AccessClaims{Role: user.Admin}, want: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/dashboard/orders", nil)
			if tt.partial {
				r.Header.Set("Hx-Request", "true")
			}
			if tt.claims != nil {
				r = r.WithContext(context.WithValue(r.Context(), AccessClaimsCtxKey{}, tt.claims))
			}
			w := httptest.NewRecorder()

			Staff(ok).ServeHTTP(w, r)

			assert.Equal(t, tt.want, w.Code)
		})
	}
}
