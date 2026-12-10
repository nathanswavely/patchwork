package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// The events embed: a patch's upcoming public events as a page made to sit
// in a frame on the patch's own website
// (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md).
//
// The page is markup, one inline stylesheet and this site's typeface. It has no script, reads no
// cookie, sets none, and the handler never looks at who is asking, so the
// same bytes go to everybody and a visitor to somebody else's site is not
// observed by this one. Those properties are what the privacy policy's
// paragraph on embeds says (legal_defaults.go); change one and change the
// other.

const (
	embedDefaultLimit = 5
	embedMaxLimit     = 20
	// embedFetch bounds the one query. It is wider than the largest limit
	// because the window opens a day back, to keep an event that has
	// started and not ended, and those rows are filtered here.
	embedFetch     = 200
	embedLookBack  = 24 * time.Hour
	embedCacheTime = "public, max-age=300"
)

var embedAccent = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

type embedRow struct {
	Time     string
	Title    string
	Href     string
	Where    string
	Paid     bool
	With     string
	LinkHref string
	LinkHost string
}

// embedDay is one day's heading and the events under it, the way the
// events list in the app groups them.
type embedDay struct {
	Label string
	Rows  []embedRow
}

type embedPage struct {
	Style     template.CSS
	Theme     string
	Found     bool
	Swatch    bool
	PatchName string
	QuiltName string
	PatchHref string
	MoreHref  string
	More      bool
	Days      []embedDay
}

// embedCSS is the whole of the embed's styling. The vendored Liquid Textile
// files are not loaded here (they are the app's, and far more than a list
// needs), but the page is drawn from their tokens so it reads as the quilt's
// own events list: the same faces, the same warm neutrals in light and dark,
// square corners, a day heading over a rule, the time in the primary color.
// The values are Liquid Textile's foundation tokens; when those change, change
// these. The patch's identity color is the small square beside its name, as
// in the app's own bar.
const embedCSS = `@font-face{font-family:"Space Grotesk Variable";font-style:normal;font-display:swap;font-weight:300 700;src:url(/embed/font.woff2) format("woff2-variations")}
:root{color-scheme:light dark;--bg:#fcfbf9;--fg:#2a2725;--mut:#67635e;--line:#e2dfd9;--pri:#0272b5;--acc:ACCENT}
@media (prefers-color-scheme:dark){:root{--bg:#1c2028;--fg:#e0dbd4;--mut:#9b958c;--line:#2a2e38;--pri:#39b4f6}}
:root[data-theme=light]{color-scheme:light;--bg:#fcfbf9;--fg:#2a2725;--mut:#67635e;--line:#e2dfd9;--pri:#0272b5}
:root[data-theme=dark]{color-scheme:dark;--bg:#1c2028;--fg:#e0dbd4;--mut:#9b958c;--line:#2a2e38;--pri:#39b4f6}
*{box-sizing:border-box}
html,body{margin:0}
body{background:var(--bg);color:var(--fg);font:400 15px/1.4 "Space Grotesk Variable","Space Grotesk",system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:4px 14px 0}
h2{margin:0;padding:12px 0 6px;font-size:.8rem;font-weight:600;color:var(--mut);border-bottom:1px solid var(--line)}
ol{list-style:none;margin:0;padding:0}
li{display:flex;gap:12px;padding:12px 4px}
.h{flex:0 0 4.75rem;font-size:.85rem;font-weight:700;color:var(--pri);line-height:1.5}
.b{min-width:0;flex:1}
a{color:inherit}
.t{font-weight:500;text-decoration:none;overflow-wrap:anywhere}
.t:hover,.t:focus{text-decoration:underline}
.p{display:inline-block;padding:.1rem .5rem;border-radius:999px;font-size:.75rem;font-weight:600;line-height:1.5;white-space:nowrap;background:color-mix(in srgb,var(--mut) 12%,transparent);box-shadow:inset 0 0 0 1px color-mix(in srgb,var(--mut) 28%,transparent)}
.w{margin:3px 0 0;font-size:.85rem;color:var(--mut);overflow-wrap:anywhere}
.w a{color:var(--pri)}
.e{margin:0;padding:16px 0;color:var(--mut)}
.f{display:flex;flex-wrap:wrap;justify-content:space-between;gap:4px 16px;margin:0;padding:10px 0;font-size:.8rem;color:var(--mut);border-top:1px solid var(--line)}
.f a{text-decoration:none}
.f a:hover,.f a:focus{text-decoration:underline}
.m{color:var(--pri);font-weight:600}
.s{display:inline-block;width:.7em;height:.7em;margin-right:.45em;background:var(--acc)}
a:focus-visible{outline:2px solid var(--pri);outline-offset:2px}
`

var embedTmpl = template.Must(template.New("embed").Parse(`<!doctype html>
<html lang="en"{{if .Theme}} data-theme="{{.Theme}}"{{end}}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{if .Found}}Events from {{.PatchName}}{{else}}Events{{end}}</title>
<style>{{.Style}}</style>
</head>
<body>
{{if not .Found}}<p class="e">No events to show.</p>
{{else}}{{range .Days}}<h2>{{.Label}}</h2>
<ol>
{{range .Rows}}<li>
<span class="h">{{.Time}}</span>
<div class="b">
<a class="t" href="{{.Href}}" target="_blank" rel="noopener">{{.Title}}</a>{{if .Paid}} <span class="p">Paid</span>{{end}}
{{if .Where}}<p class="w">{{.Where}}</p>
{{end}}{{if .With}}<p class="w">With {{.With}}</p>
{{end}}{{if .LinkHref}}<p class="w"><a href="{{.LinkHref}}" target="_blank" rel="noopener noreferrer nofollow">Tickets &amp; details on {{.LinkHost}}</a></p>
{{end}}</div>
</li>
{{end}}</ol>
{{else}}<p class="e">No upcoming events.</p>
{{end}}<p class="f">{{if .More}}<a class="m" href="{{.MoreHref}}" target="_blank" rel="noopener">More events</a>{{end}}<a href="{{.PatchHref}}" target="_blank" rel="noopener">{{if .Swatch}}<span class="s"></span>{{end}}{{.PatchName}} on {{.QuiltName}}</a></p>
{{end}}</body>
</html>
`))

// NodeEventsEmbed handles GET /embed/patches/{slug}/events.
//
// It answers for an active public patch and for nothing else. A private
// patch, an unclaimed one, an archived or removed one and a slug nobody has
// are one response, byte for byte, so the route cannot be asked whether a
// patch exists.
//
// Query parameters, all optional and all the host's to choose: `limit`
// (1 to 20, default 5), `theme` (`light` or `dark`; otherwise the visitor's
// own preference) and `accent` (six hex digits). A value that does not parse
// is ignored and never an error, because an error would be drawn in the
// middle of somebody's website.
func NodeEventsEmbed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page := embedPage{}
		if t := q.Get("theme"); t == "light" || t == "dark" {
			page.Theme = t
		}
		accent := "transparent"

		node, ok := publicFeedNode(db, r.PathValue("slug"))
		if !ok || node.Status != "active" {
			writeEmbed(w, r, http.StatusNotFound, page, accent)
			return
		}

		limit := embedDefaultLimit
		if n, err := strconv.Atoi(q.Get("limit")); err == nil && n >= 1 && n <= embedMaxLimit {
			limit = n
		}
		if a := q.Get("accent"); embedAccent.MatchString(a) {
			accent = "#" + strings.ToLower(a)
			page.Swatch = true
		}

		now := time.Now()
		events, err := publicNodeEventsSince(db, node.ID, clock.Format(now.Add(-embedLookBack)), embedFetch)
		if err != nil {
			writeEmbed(w, r, http.StatusNotFound, embedPage{Theme: page.Theme}, "transparent")
			return
		}
		upcoming := events[:0]
		for _, e := range events {
			if embedStillAhead(e, now) {
				upcoming = append(upcoming, e)
			}
		}
		if len(upcoming) > limit {
			page.More = true
			upcoming = upcoming[:limit]
		}

		slug := r.PathValue("slug")
		patchZone := resolveNodeZone(db, nodeStoredZone(db, node.ID))
		facts := embedEventFacts(db, upcoming)
		for _, e := range upcoming {
			zone := facts[e.ID].Zone
			if zone == "" {
				zone = patchZone
			}
			day, row := embedRowFor(e, zone, patchZone, e.NodeSlug == slug, now, cfg.Instance.Domain)
			row.Paid = facts[e.ID].Paid
			if n := len(page.Days); n == 0 || page.Days[n-1].Label != day {
				page.Days = append(page.Days, embedDay{Label: day})
			}
			last := &page.Days[len(page.Days)-1]
			last.Rows = append(last.Rows, row)
		}

		page.Found = true
		page.PatchName = node.Name
		page.QuiltName = settings.EffectiveName(db, cfg)
		page.PatchHref = weblink.Absolute(cfg.Instance.Domain, weblink.Patch(slug))
		page.MoreHref = weblink.Absolute(cfg.Instance.Domain, weblink.PatchEvents(slug))
		writeEmbed(w, r, http.StatusOK, page, accent)
	}
}

// embedStillAhead keeps an event that has not started, and one that has
// started and names an end still to come.
func embedStillAhead(e feedEvent, now time.Time) bool {
	start, err := clock.Parse(e.StartsAt)
	if err != nil {
		return false
	}
	if !start.Before(now) {
		return true
	}
	if e.EndsAt == nil {
		return false
	}
	end, err := clock.Parse(*e.EndsAt)
	return err == nil && end.After(now)
}

func nodeStoredZone(db *database.DB, nodeID string) string {
	var tz string
	db.QueryRow(`SELECT COALESCE(timezone,'') FROM nodes WHERE id = ?`, nodeID).Scan(&tz)
	return tz
}

// embedFacts is what the embed shows of an event beyond what a feed row
// carries.
type embedFacts struct {
	Zone string
	Paid bool
}

// embedEventFacts looks up the zone each event happens in (docs/adr/045) and
// whether somebody said it is a paid one
// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md), for rows
// publicNodeEventsSince already decided to show. It filters nothing. Unsaid
// stays unsaid: there is no "free", so a row either says Paid or says
// nothing.
func embedEventFacts(db *database.DB, events []feedEvent) map[string]embedFacts {
	facts := map[string]embedFacts{}
	if len(events) == 0 {
		return facts
	}
	args := []any{settings.EffectiveTimezone(db)}
	marks := make([]string, len(events))
	for i, e := range events {
		marks[i] = "?"
		args = append(args, e.ID)
	}
	rows, err := db.Query(`SELECT e.id, `+eventZoneSQL+`, COALESCE(e.admission,'')
		FROM events e JOIN nodes n ON e.node_id = n.id
		WHERE e.id IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return facts
	}
	defer rows.Close()
	for rows.Next() {
		var id, zone, admission string
		if rows.Scan(&id, &zone, &admission) == nil {
			facts[id] = embedFacts{Zone: zone, Paid: validAdmission(admission)}
		}
	}
	return facts
}

// embedRowFor renders one event at the wall clock of where it happens, and
// names the day it falls under. The zone is named only when it is not the
// patch's own: the reader is on the patch's website, so the patch's clock is
// the one they assume.
func embedRowFor(e feedEvent, zone, patchZone string, own bool, now time.Time, domain string) (day string, row embedRow) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	start, _ := clock.Parse(e.StartsAt)
	start = start.In(loc)

	day = start.Format("Mon, Jan 2")
	if start.Year() != now.In(loc).Year() {
		day = start.Format("Mon, Jan 2, 2006")
	}
	row = embedRow{
		Time:  start.Format("3:04 PM"),
		Title: e.Title,
		Href:  weblink.Absolute(domain, weblink.Event(e.ID)),
		Where: e.Location,
	}
	if !sameClock(zone, patchZone, start) {
		row.Time += " " + start.Format("MST")
	}
	if !own {
		row.With = e.NodeName
	}
	if u, err := url.Parse(e.EventURL); err == nil && e.EventURL != "" &&
		(u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		row.LinkHref = e.EventURL
		row.LinkHost = strings.TrimPrefix(u.Host, "www.")
	}
	return day, row
}

// sameClock says whether two zones read the same at an instant: two names
// for one clock are not a difference worth printing.
func sameClock(a, b string, at time.Time) bool {
	if a == b {
		return true
	}
	la, errA := time.LoadLocation(a)
	lb, errB := time.LoadLocation(b)
	if errA != nil || errB != nil {
		return false
	}
	_, oa := at.In(la).Zone()
	_, ob := at.In(lb).Zone()
	return oa == ob
}

// writeEmbed renders the page and sends it with the headers the embed
// promises. Every response from the route leaves through here, the refusal
// included, so the headers cannot differ between a patch that may be
// embedded and one that may not.
func writeEmbed(w http.ResponseWriter, r *http.Request, status int, page embedPage, accent string) {
	css := strings.Replace(embedCSS, "ACCENT", accent, 1)
	page.Style = template.CSS(css)
	var body bytes.Buffer
	if err := embedTmpl.Execute(&body, page); err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	styleSum := sha256.Sum256([]byte(css))
	bodySum := sha256.Sum256(body.Bytes())
	etag := `"` + hex.EncodeToString(bodySum[:])[:32] + `"`

	h := w.Header()
	// Framing is the point of this page, so it is allowed here and nowhere
	// else (middleware.NoFraming covers the app). Everything else is shut:
	// no script can run, nothing can be fetched but this site's own typeface
	// (EmbedFont), no form can post, and the
	// sandbox holds even where a host's own iframe tag left it off.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'sha256-"+
		base64.StdEncoding.EncodeToString(styleSum[:])+"'; font-src 'self'; base-uri 'none'; form-action 'none'; "+
		"frame-ancestors *; sandbox allow-popups allow-popups-to-escape-sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", embedCacheTime)
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(body.Bytes())
}

// EmbedFont handles GET /embed/font.woff2: the quilt's body typeface, for
// the embed and nothing else. A framed page is sandboxed, so the browser
// treats its font request as coming from another site and wants the header
// that says anyone may use the file; the app's own copy under /assets/ does
// not send it. The handler reads nothing about the caller and sets no
// cookie. With no bundle to read from it answers 404 and the page falls back
// to the system face.
func EmbedFont(assets fs.FS) http.HandlerFunc {
	var font []byte
	if assets != nil {
		if names, _ := fs.Glob(assets, "assets/space-grotesk-latin-wght-normal-*.woff2"); len(names) > 0 {
			font, _ = fs.ReadFile(assets, names[0])
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if len(font) == 0 {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "font/woff2")
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Cache-Control", "public, max-age=86400")
		h.Set("X-Content-Type-Options", "nosniff")
		w.Write(font)
	}
}
