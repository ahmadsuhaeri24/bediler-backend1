package handler

import "net/http"

// Handler is the single Vercel Go Function entry point.
func Handler(w http.ResponseWriter, r *http.Request) {
	// vercel.json rewrites /api/* here and preserves the original route in __path.
	if original := r.URL.Query().Get("__path"); original != "" {
		r.URL.Path = original
		r.URL.RawQuery = ""
	}
	serve(w, r)
}
