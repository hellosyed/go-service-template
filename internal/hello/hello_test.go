package hello

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHello(t *testing.T) {
	routes := Routes(slog.New(slog.DiscardHandler))
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{http.MethodGet, "/v1/hello/Ada", http.StatusOK, `{"message":"Hello, Ada!"}`},
		{http.MethodGet, "/v1/hello/" + strings.Repeat("a", maxName+1), http.StatusBadRequest, `{"error":"name is too long"}`},
		{http.MethodPost, "/v1/hello/Ada", http.StatusMethodNotAllowed, "Method Not Allowed"},
		{http.MethodGet, "/v1/nothing", http.StatusNotFound, "404 page not found"},
	} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, http.NoBody))
		if rec.Code != tc.status || strings.TrimSpace(rec.Body.String()) != tc.body {
			t.Errorf("%s %s: got %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}
