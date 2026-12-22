package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMovedToDashboard(t *testing.T) {
	tests := map[string]string{
		"/orders":                 "/dashboard/orders",
		"/orders/abc/edit":        "/dashboard/orders/abc/edit",
		"/clients?page=2&sort=up": "/dashboard/clients?page=2&sort=up",
	}

	for from, want := range tests {
		t.Run(from, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, from, nil)
			w := httptest.NewRecorder()

			movedToDashboard().ServeHTTP(w, r)

			assert.Equal(t, http.StatusMovedPermanently, w.Code)
			assert.Equal(t, want, w.Header().Get("Location"))
		})
	}
}
