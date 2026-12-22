package middleware

import (
	"fmt"
	"html"
	"log"
	"net/http"
	"path"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// SEO wraps a SPA handler to inject Open Graph meta tags into index.html
// for crawler-friendly rendering. It reads the SPA HTML once at startup
// and performs string replacement per request. Instance name/description
// are read per request so admin-UI renames (docs/adr/014) apply without a
// restart.
func SEO(db *database.DB, cfg *config.Config, spaHTML []byte) func(http.Handler) http.Handler {
	template := string(spaHTML)
	domain := cfg.Instance.Domain

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Path

			// Pass through API routes and static assets unchanged.
			if strings.HasPrefix(p, "/api/") {
				next.ServeHTTP(w, r)
				return
			}

			ext := path.Ext(p)
			if ext != "" && ext != ".html" {
				next.ServeHTTP(w, r)
				return
			}

			instanceName := settings.EffectiveName(db, cfg)
			instanceDesc := settings.EffectiveDescription(db, cfg)

			// Determine OG tags based on route.
			ogTitle := instanceName
			ogDesc := instanceDesc
			ogURL := "https://" + domain + p
			ogType := "website"

			segments := strings.Split(strings.Trim(p, "/"), "/")

			if p == "/events" || p == "/events/my" {
				// A filtered events list is a link people share (#507), so
				// its preview says which list it is rather than only the
				// quilt's name, and its canonical URL keeps the filter: a
				// crawler that follows og:url to a bare /events would title
				// the link with the unfiltered page.
				title, query := eventsListPreview(r.URL.Query(), p == "/events/my", func(name string) bool {
					var one int
					return db.QueryRow(
						"SELECT 1 FROM tags WHERE name = ? AND status = 'approved'", name,
					).Scan(&one) == nil
				})
				ogTitle = title + " | " + instanceName
				if query != "" {
					ogURL += "?" + query
				}
			} else if len(segments) >= 2 && segments[0] == "patches" {
				slug := segments[1]
				var name, desc string
				err := db.QueryRow(
					"SELECT name, COALESCE(description, '') FROM nodes WHERE slug = ? AND status IN ('active','unclaimed') AND removed_at IS NULL",
					slug,
				).Scan(&name, &desc)
				if err == nil && name != "" {
					ogTitle = name + " | " + instanceName
					if desc != "" {
						ogDesc = desc
					}
				}
			} else if len(segments) >= 2 && segments[0] == "events" {
				id := segments[1]
				var title, desc string
				// Same gate as the public event endpoints: no OG preview for
				// pending, removed, or non-public events, nor for events
				// whose patch is archived or removed.
				//
				// The visibility clause was missing and the comment was
				// already promising it. It matters the moment an event can
				// name a tier: this runs for every request the SPA handler
				// serves, with no session in hand, so a members-only
				// night's title and description went into the page a
				// crawler reads. Public only, and no tiered read here —
				// an OG tag has no viewer to ask about.
				err := db.QueryRow(
					`SELECT e.title, COALESCE(e.description, '') FROM events e
					 JOIN nodes n ON n.id = e.node_id
					 WHERE e.id = ? AND e.removed_at IS NULL AND e.status = 'active'
					   AND e.visibility = 'public'
					   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`,
					id,
				).Scan(&title, &desc)
				if err == nil && title != "" {
					ogTitle = title + " | " + instanceName
					if desc != "" {
						ogDesc = desc
					}
				}
			}

			// Truncate description for OG tags.
			if len(ogDesc) > 200 {
				ogDesc = ogDesc[:197] + "..."
			}

			// Build the OG meta tags.
			ogTags := fmt.Sprintf(
				`<meta property="og:title" content="%s" />`+"\n"+
					`    <meta property="og:description" content="%s" />`+"\n"+
					`    <meta property="og:url" content="%s" />`+"\n"+
					`    <meta property="og:type" content="%s" />`+"\n"+
					`    <meta property="og:site_name" content="%s" />`,
				html.EscapeString(ogTitle),
				html.EscapeString(ogDesc),
				html.EscapeString(ogURL),
				ogType,
				html.EscapeString(instanceName),
			)

			// Inject OG tags before </head>.
			modified := strings.Replace(template, "</head>", ogTags+"\n  </head>", 1)

			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if _, err := w.Write([]byte(modified)); err != nil {
				log.Printf("middleware: write seo response: %v", err)
			}
		})
	}
}
