
package handler

import (
	"net/http"

	backend "marketplace-backend/backend"
)

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")

		allowedOrigins := map[string]bool{
			"https://new-kappa-six-20.vercel.app": true,
			"https://www.bedilerindonesia.com": true,
            "https://bedilerindonesia.com":     true,
		}

		if allowedOrigins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
			w.Header().Set("Access-Control-Max-Age", "86400")
		}

		if r.Method == http.MethodOptions {
			if !allowedOrigins[origin] {
				http.Error(w, "Origin tidak diizinkan", http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// Handler is the single Vercel Go Function entry point.
func Handler(w http.ResponseWriter, r *http.Request) {
	if original := r.URL.Query().Get("__path"); original != "" {
		r.URL.Path = original
		r.URL.RawQuery = ""
	}

	handler := http.HandlerFunc(backend.Serve)
	corsMiddleware(handler).ServeHTTP(w, r)
}
