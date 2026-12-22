package middleware

import "net/http"

// spaCSP is the Content-Security-Policy for the Patchwork SPA.
//
// Directives match the resources the bundled app loads:
//   - script-src 'self': Vite ES modules and /theme-init.js; no inline scripts
//     and no eval.
//   - worker-src 'self': MapLibre's vector-tile worker, bundled as a hashed
//     same-origin asset via `?worker&url` and registered with setWorkerUrl.
//   - style-src 'self' 'unsafe-inline': bundled stylesheets plus Svelte inline
//     style bindings and Leaflet/MapLibre positioning styles.
//   - img-src 'self' data: blob: https:: local uploads and quilt icons, Liquid
//     Textile SVG data URIs, MapLibre sprite blobs, OSM raster tiles, and
//     external HTTPS event/patch images.
//   - font-src 'self' data:: self-hosted @fontsource typefaces (never Google).
//   - connect-src 'self' https:: same-origin API calls (including loopback in
//     dev/e2e), OpenFreeMap vector tiles/styles/glyphs, and remote quilts.
//   - object-src 'none', base-uri 'none', form-action 'self': defense in depth
//     against plugin embeds, base-tag hijacking, and cross-origin form posts.
//   - frame-ancestors 'none': forbids framing the signed-in app (clickjacking).
const spaCSP = "default-src 'self'; " +
	"script-src 'self'; " +
	"worker-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: https:; " +
	"font-src 'self' data:; " +
	"connect-src 'self' https:; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// NoFraming sets browser security headers on the wrapped handler's responses:
// clickjacking protection (X-Frame-Options, frame-ancestors 'none'), a
// defense-in-depth Content-Security-Policy, X-Content-Type-Options, and
// Referrer-Policy.
//
// It wraps the SPA: a signed-in page drawn invisibly under somebody else's
// button is how a click gets stolen, and sending nosniff and Referrer-Policy
// here protects direct/non-Caddy deployments as well as Caddy-fronted ones
// (where Caddyfile only sets them when unset).
//
// The one page meant to be framed is the events embed, which is registered
// outside the SPA and sends its own headers
// (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md).
func NoFraming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", spaCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}
