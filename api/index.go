package handler

import (
    "net/http"

    backend "marketplace-backend/internal/backend"
)

// Handler is the single Vercel Go Function entry point.
func Handler(w http.ResponseWriter, r *http.Request) {
    if original := r.URL.Query().Get("__path"); original != "" {
        r.URL.Path = original
        r.URL.RawQuery = ""
    }
    backend.Serve(w, r)
}
