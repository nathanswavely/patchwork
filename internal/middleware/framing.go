package middleware

import "net/http"

// NoFraming tells browsers not to draw the wrapped handler's pages inside a
// frame on another site. It wraps the SPA: a signed-in page drawn invisibly
// under somebody else's button is how a click gets stolen.
//
// The one page meant to be framed is the events embed, which is registered
// outside the SPA and sends its own headers
// (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md).
func NoFraming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}
