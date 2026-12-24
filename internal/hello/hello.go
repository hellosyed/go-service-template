// Package hello is an example. Replace it with what your service does.
package hello

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"unicode/utf8"
)

const maxName = 64

// Routes returns the handlers of this package.
func Routes(log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/hello/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if utf8.RuneCountInString(name) > maxName {
			respond(w, http.StatusBadRequest, map[string]string{"error": "name is too long"})
			return
		}
		// Logged with the context of the request, so the line has its trace ID.
		log.DebugContext(r.Context(), "saying hello", "name", name)
		respond(w, http.StatusOK, map[string]string{"message": "Hello, " + name + "!"})
	})
	return mux
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body) // the caller may be gone
}
