package middleware

import (
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// A patch can change its address, and every address it gave up keeps
// leading to it (docs/adr/2026-12-07-a-patch-can-change-its-address.md).
// The old one is printed on flyers and QR codes, stored in other quilts'
// remote follows, subscribed to as a calendar feed and linked from old
// notifications, and none of those can be updated from here.
//
// So the answer is given once, in front of the router, rather than in each
// of the dozens of handlers that read a slug from the path: a handler that
// was missed would 404 a renamed patch on one page while the rest worked.

// slugPathPrefixes are the paths whose next segment is a patch's slug and
// which are answered in place. Every registered route that takes {slug} sits
// under one of them, and TestEverySlugRouteFollowsARename in cmd/patchwork
// fails the build when a new one does not. The embed is here because its
// address is pasted into other people's websites, which is the address a
// patch can least go round and update.
var slugPathPrefixes = []string{"/api/v1/nodes/", "/api/v1/admin/nodes/", "/embed/patches/"}

// SlugPathPrefixes lists the path prefixes a retired slug is rewritten
// under, for the test that holds every {slug} route to them.
func SlugPathPrefixes() []string {
	return append([]string(nil), slugPathPrefixes...)
}

// CurrentSlugFor answers the slug a patch now has for an address it has
// given up, or "" when retired is no patch's old address. An address some
// patch holds today is never answered for, so a stray history row can only
// fail to redirect, never steal a live address. A removed patch is not
// answered for either, so an old link does not name where it went; an
// archived one still is, because its page tells its own admins it is archived
// and is the same 404 to everyone else.
func CurrentSlugFor(db *database.DB, retired string) string {
	if retired == "" {
		return ""
	}
	var slug string
	if err := db.QueryRow(
		`SELECT n.slug FROM node_slug_history h
		   JOIN nodes n ON n.id = h.node_id
		  WHERE h.slug = ?
		    AND n.removed_at IS NULL
		    AND NOT EXISTS (SELECT 1 FROM nodes live WHERE live.slug = h.slug)`,
		retired,
	).Scan(&slug); err != nil {
		return ""
	}
	return slug
}

// PublicCurrentSlugFor answers the slug a public, active or unclaimed patch
// now has for an address it has given up, or "" otherwise. Used for the
// unauthenticated /patches/{old-slug} 302 redirect so anonymous callers cannot
// discover the current slug of a private or archived patch via redirect.
func PublicCurrentSlugFor(db *database.DB, retired string) string {
	if retired == "" {
		return ""
	}
	var slug string
	if err := db.QueryRow(
		`SELECT n.slug FROM node_slug_history h
		   JOIN nodes n ON n.id = h.node_id
		  WHERE h.slug = ?
		    AND n.visibility = 'public'
		    AND n.status IN ('active', 'unclaimed')
		    AND n.removed_at IS NULL
		    AND NOT EXISTS (SELECT 1 FROM nodes live WHERE live.slug = h.slug)`,
		retired,
	).Scan(&slug); err != nil {
		return ""
	}
	return slug
}

// RetiredSlugs sends a request for a patch's old address to its current
// one. An API or embed request is rewritten in place, so a feed reader,
// another quilt, a framed calendar or an old bookmark gets its answer
// without a hop and a write lands
// on the right patch; the body it gets back names the current slug. A page
// load under /patches/ is redirected instead, so the address bar shows the
// address the patch uses now. The redirect is temporary, because a patch
// can take an old address back and a browser keeps a permanent redirect
// for good.
func RetiredSlugs(db *database.DB, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		for _, prefix := range slugPathPrefixes {
			rest, ok := strings.CutPrefix(path, prefix)
			if !ok {
				continue
			}
			seg, tail, hasTail := strings.Cut(rest, "/")
			if current := CurrentSlugFor(db, seg); current != "" {
				newPath := prefix + current
				if hasTail {
					newPath += "/" + tail
				}
				r2 := new(http.Request)
				*r2 = *r
				u := *r.URL
				u.Path = newPath
				u.RawPath = ""
				r2.URL = &u
				r = r2
			}
			break
		}

		if rest, ok := strings.CutPrefix(path, "/patches/"); ok && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			seg, tail, hasTail := strings.Cut(rest, "/")
			if current := PublicCurrentSlugFor(db, seg); current != "" {
				target := "/patches/" + current
				if hasTail {
					target += "/" + tail
				}
				if r.URL.RawQuery != "" {
					target += "?" + r.URL.RawQuery
				}
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}
