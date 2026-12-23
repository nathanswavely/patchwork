package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// feedEvent is one row bound for an outbound feed.
type feedEvent struct {
	ID          string
	Title       string
	Description string
	Location    string
	Latitude    *float64
	Longitude   *float64
	StartsAt    string
	EndsAt      *string
	// EventURL is the event's own page out on the web (docs/adr/079).
	EventURL  string
	NodeSlug  string
	NodeName  string
	CreatedAt string
	UpdatedAt string
}

const feedWindowBack = 30 * 24 * time.Hour
const feedMaxEvents = 500

func scanFeedEvents(db *database.DB, query string, args ...any) ([]feedEvent, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []feedEvent{}
	for rows.Next() {
		var e feedEvent
		if err := rows.Scan(&e.ID, &e.Title, &e.Description, &e.Location, &e.Latitude,
			&e.Longitude, &e.StartsAt, &e.EndsAt, &e.EventURL, &e.NodeSlug, &e.NodeName,
			&e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// feedDescription is the description a subscriber reads, with the event's
// own page appended when it has one (docs/adr/079).
//
// An imported show's whole value is often the link — that is where the
// tickets are — and a subscriber reading this in Apple Calendar or a feed
// reader never sees the Patchwork page it came from. ICS offers exactly one
// URL property and it is spent on the permalink, so the second address goes
// where every client will still render it.
func feedDescription(e feedEvent) string {
	if e.EventURL == "" {
		return e.Description
	}
	if e.Description == "" {
		return e.EventURL
	}
	return e.Description + "\n\n" + e.EventURL
}

// feedEtag derives a cache validator from the feed's contents; calendar
// apps poll aggressively and an unchanged feed should cost nothing.
func feedEtag(events []feedEvent) string {
	h := sha256.New()
	for _, e := range events {
		_, _ = fmt.Fprintf(h, "%s|%s\n", e.ID, e.UpdatedAt)
	}
	return `"` + hex.EncodeToString(h.Sum(nil))[:32] + `"`
}

// escapeICSText escapes an iCalendar TEXT value (RFC 5545 §3.3.11).
func escapeICSText(s string) string {
	r := strings.NewReplacer("\\", "\\\\", ";", "\\;", ",", "\\,", "\n", "\\n", "\r", "")
	return r.Replace(s)
}

func writeICS(w http.ResponseWriter, r *http.Request, cfg *config.Config, calName string, events []feedEvent, isPublic, varyCookie bool) {
	if varyCookie {
		w.Header().Add("Vary", "Cookie")
	}
	if isPublic {
		w.Header().Set("Cache-Control", "public, max-age=300")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}

	etag := feedEtag(events)
	if r.Header.Get("If-None-Match") == etag {
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}

	// go-ical refuses to encode a componentless VCALENDAR (RFC 5545 wants
	// ≥1 component), which would turn a quiet venue's feed into a
	// zero-byte 200 that calendar apps reject. Serve the minimal empty
	// calendar by hand — clients accept it, and the subscription stays
	// valid until the first event arrives.
	if len(events) == 0 {
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("ETag", etag)
		if _, err := fmt.Fprintf(w, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Patchwork//%s//EN\r\nX-WR-CALNAME:%s\r\nEND:VCALENDAR\r\n",
			escapeICSText(cfg.Instance.Domain), escapeICSText(calName)); err != nil {
			log.Printf("feeds: write empty ics: %v", err)
		}
		return
	}

	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//Patchwork//"+cfg.Instance.Domain+"//EN")
	// De-facto standard calendar name properties.
	cal.Props.SetText("X-WR-CALNAME", calName)

	for _, fe := range events {
		start, err := clock.Parse(fe.StartsAt)
		if err != nil {
			continue // an event a calendar can't place has no feed row
		}
		ev := ical.NewEvent()
		ev.Props.SetText(ical.PropUID, fe.ID+"@"+cfg.Instance.Domain)
		if stamp, err := clock.Parse(fe.UpdatedAt); err == nil {
			ev.Props.SetDateTime(ical.PropDateTimeStamp, stamp.UTC())
		} else {
			ev.Props.SetDateTime(ical.PropDateTimeStamp, start.UTC())
		}
		ev.Props.SetDateTime(ical.PropDateTimeStart, start.UTC())
		if fe.EndsAt != nil {
			if end, err := clock.Parse(*fe.EndsAt); err == nil {
				ev.Props.SetDateTime(ical.PropDateTimeEnd, end.UTC())
			}
		}
		ev.Props.SetText(ical.PropSummary, fe.Title)
		if desc := feedDescription(fe); desc != "" {
			ev.Props.SetText(ical.PropDescription, desc)
		}
		if fe.Location != "" {
			ev.Props.SetText(ical.PropLocation, fe.Location)
		}
		if fe.Latitude != nil && fe.Longitude != nil {
			geo := ical.NewProp(ical.PropGeo)
			geo.Value = strconv.FormatFloat(*fe.Latitude, 'f', -1, 64) + ";" + strconv.FormatFloat(*fe.Longitude, 'f', -1, 64)
			ev.Props.Set(geo)
		}
		// URL stays the Patchwork page, which is the one address that
		// always exists and always resolves; a calendar shows exactly one.
		// The event's own page rides in the description (docs/adr/079),
		// where every client renders it as a followable link.
		ev.Props.SetText(ical.PropURL, weblink.Absolute(cfg.Instance.Domain, weblink.Event(fe.ID)))
		cal.Children = append(cal.Children, ev.Component)
	}

	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("ETag", etag)
	if err := ical.NewEncoder(w).Encode(cal); err != nil {
		// Headers are gone; nothing to do but log-level silence. The
		// client sees a truncated body and retries on its next poll.
		return
	}
}

// feedNode is a patch that keeps a public calendar.
type feedNode struct {
	ID     string
	Name   string
	Status string
}

// publicFeedNode finds the patch a public calendar may be served for: public,
// alive, and active or unclaimed. Every anonymous per-patch surface (the ICS
// and RSS feeds, the embed) asks here, so the rule is written once.
func publicFeedNode(db *database.DB, slug string) (feedNode, bool) {
	n := feedNode{}
	err := db.QueryRow(
		`SELECT id, name, status FROM nodes WHERE slug = ? AND visibility = 'public'
		 AND status IN ('active','unclaimed') AND removed_at IS NULL`, slug,
	).Scan(&n.ID, &n.Name, &n.Status)
	return n, err == nil
}

// publicNodeEventsSince is what a signed-out reader sees on one public
// patch's calendar from an instant on. It is the one copy of that rule: the
// feeds and the embed differ only in the window they ask for.
func publicNodeEventsSince(db *database.DB, nodeID, since string, limit int) ([]feedEvent, error) {
	// Own events plus confirmed event links (docs/adr/032) — a linked
	// gig belongs on the patch's public calendar. The owner patch must
	// itself be public and alive for its events to blend here.
	return scanFeedEvents(db,
		`SELECT e.id, `+feedTitleSQL+`, e.description, e.location, e.latitude, e.longitude,
		 e.starts_at, e.ends_at, COALESCE(e.event_url,''), n.slug, n.name, e.created_at, e.updated_at
		 FROM events e JOIN nodes n ON e.node_id = n.id
		 WHERE (e.node_id = ? OR EXISTS (
		    SELECT 1 FROM event_links el WHERE el.event_id = e.id
		    AND el.node_id = ? AND el.status = 'confirmed'))
		 AND (n.visibility = 'public' OR n.id = ?)
		 AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL
		 AND e.status = 'active' AND e.visibility = 'public'
		 AND e.removed_at IS NULL AND e.starts_at >= ?
		 ORDER BY e.starts_at LIMIT ?`, nodeID, nodeID, nodeID, since, limit)
}

// publicNodeFeedEvents loads the feed rows for one public patch.
func publicNodeFeedEvents(db *database.DB, slug string) (nodeName string, events []feedEvent, ok bool) {
	node, found := publicFeedNode(db, slug)
	if !found {
		return "", nil, false
	}
	events, err := publicNodeEventsSince(db, node.ID,
		clock.Format(time.Now().Add(-feedWindowBack)), feedMaxEvents)
	if err != nil {
		return "", nil, false
	}
	return node.Name, events, true
}

// NodeICSFeed handles GET /api/v1/nodes/{slug}/events.ics — the
// subscribable public calendar of one patch (docs/adr/031). Anonymous,
// public events only; also how one Patchwork becomes another's source.
func NodeICSFeed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName, events, ok := publicNodeFeedEvents(db, r.PathValue("slug"))
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeICS(w, r, cfg, nodeName+" — "+cfg.Instance.Name, events, true, false)
	}
}

// EventICS handles GET /api/v1/events/{id}/event.ics — one event as a
// file you can open (docs/adr/093 decision 5).
//
// The subscribable feeds above answer "keep me current with this patch".
// This answers the other half: somebody saw one show on the quilt and
// wants that one night in their own calendar, without taking the venue's
// whole year with it. Patchwork tells nobody about an event, so this
// affordance and the patch subscription are the whole of how an event
// reaches a person who asked for it.
//
// It carries the same UID the patch feed would give it, deliberately. A
// person who downloads tonight's show and later subscribes to the venue
// gets one entry reconciled, not two side by side.
//
// The honest limit, stated in the ADR: a downloaded file is a copy, not a
// live link. If the show moves, this copy is wrong and nothing corrects
// it. That is the accepted cost of not notifying, not an oversight.
func EventICS(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		eventID := r.PathValue("id")

		var fe feedEvent
		var nodeID, visibility string
		err := db.QueryRow(
			`SELECT e.id, `+feedTitleSQL+`, e.description, e.location, e.latitude, e.longitude,
			 e.starts_at, e.ends_at, COALESCE(e.event_url,''), n.slug, n.name,
			 e.created_at, e.updated_at, e.node_id, e.visibility
			 FROM events e JOIN nodes n ON e.node_id = n.id
			 WHERE e.id = ? AND e.removed_at IS NULL AND e.status = 'active'
			   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`, eventID,
		).Scan(&fe.ID, &fe.Title, &fe.Description, &fe.Location, &fe.Latitude, &fe.Longitude,
			&fe.StartsAt, &fe.EndsAt, &fe.EventURL, &fe.NodeSlug, &fe.NodeName,
			&fe.CreatedAt, &fe.UpdatedAt, &nodeID, &visibility)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		// The event's tier against this viewer's role on the event's OWN
		// patch, which is the rule ListEvents and GetEvent already apply —
		// a confirmed link never widens visibility. A private patch is
		// unlisted rather than locked, so its public events stay
		// downloadable by anyone holding the link, exactly as its page
		// stays readable.
		if !canReadEvent(db, middleware.UserFromContext(r.Context()), nodeID, visibility) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		// Named for the event, so a downloads folder holding six of these
		// says which is which.
		w.Header().Set("Content-Disposition", `attachment; filename="`+generateSlug(fe.Title)+`.ics"`)
		writeICS(w, r, cfg, fe.Title, []feedEvent{fe}, visibility == "public", true)
	}
}

// RSS 2.0 skeleton, stdlib xml only.
type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}
type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}
type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate,omitempty"`
}

// NodeRSSFeed handles GET /api/v1/nodes/{slug}/events.rss — the same
// public events as the ICS feed, for feed readers and site embeds.
func NodeRSSFeed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName, events, ok := publicNodeFeedEvents(db, r.PathValue("slug"))
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		slug := r.PathValue("slug")
		writeRSS(w, r, cfg, rssChannel{
			Title:       nodeName + " — events",
			Link:        weblink.Absolute(cfg.Instance.Domain, weblink.PatchEvents(slug)),
			Description: "Events from " + nodeName + " on " + cfg.Instance.Name,
		}, events)
	}
}

// writeRSS renders events as an RSS 2.0 channel. Every RSS feed goes
// through here, so an item's GUID is the same `{id}@{domain}` the ICS UID
// is, whichever feed carried it.
func writeRSS(w http.ResponseWriter, r *http.Request, cfg *config.Config, channel rssChannel, events []feedEvent) {
	etag := feedEtag(events)
	if rssNotModified(w, r, etag) {
		return
	}

	for _, e := range events {
		desc := feedDescription(e)
		if when, err := clock.Parse(e.StartsAt); err == nil {
			stamp := when.UTC().Format("Monday, January 2 2006, 15:04 MST")
			if desc == "" {
				desc = stamp
			} else {
				desc = stamp + "\n\n" + desc
			}
		}
		item := rssItem{
			Title:       e.Title,
			Link:        weblink.Absolute(cfg.Instance.Domain, weblink.Event(e.ID)),
			GUID:        e.ID + "@" + cfg.Instance.Domain,
			Description: desc,
		}
		if created, err := clock.Parse(e.CreatedAt); err == nil {
			item.PubDate = created.UTC().Format(time.RFC1123Z)
		}
		channel.Items = append(channel.Items, item)
	}
	writeRSSBody(w, etag, channel)
}

// rssNotModified answers a conditional request for an unchanged feed.
func rssNotModified(w http.ResponseWriter, r *http.Request, etag string) bool {
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	return false
}

// writeRSSBody is the part of an RSS response every feed shares, event or
// proposal: the same headers and the same document shape.
func writeRSSBody(w http.ResponseWriter, etag string, channel rssChannel) {
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=300")
	if _, err := w.Write([]byte(xml.Header)); err != nil {
		log.Printf("feeds: write rss header: %v", err)
		return
	}
	doc := rssDoc{Version: "2.0", Channel: channel}
	if err := xml.NewEncoder(w).Encode(doc); err != nil {
		log.Printf("feeds: encode rss: %v", err)
	}
}

// discoveryFeedEvents loads the rows for a feed nobody signs in to: the
// whole quilt's, or one tag's when tagID is set
// (docs/adr/2026-12-04-a-tag-and-the-quilt-keep-a-calendar.md).
//
// It is the public events list as an anonymous reader gets it, and nothing
// wider. The tier comes from eventVisibleSQL with no viewer, which is
// public-only; the follower_permissions ceiling only ever narrows the
// followers tier, so it has nothing left to read down here. A private patch
// is out, because this is discovery. A diverged lining is out where the
// quilt's own policy hides it, since that is the one half of the
// strictest-wins rule a feed can know; the per-person switches (amended
// linings, declared AI work) belong to a viewer this request does not have.
//
// A tag feed is the union of the patch feeds of every public patch wearing
// the tag. So it carries a confirmed co-host's events as the patch feed
// does, but only through a co-host that is itself public, alive and not
// hidden by the lining policy: a patch that discovery does not list cannot
// pull an event into a discovery feed with its tag.
func discoveryFeedEvents(db *database.DB, tagID string) ([]feedEvent, error) {
	tier, args := eventVisibleSQL("e", nil)
	conditions := []string{
		tier,
		"e.status = 'active'", "e.removed_at IS NULL",
		"n.visibility = 'public'", "n.status IN ('active','unclaimed')", "n.removed_at IS NULL",
		"e.starts_at >= ?",
	}
	args = append(args, clock.Format(time.Now().Add(-feedWindowBack)))

	var hidden []any
	if quiltHidesAmendedLinings(db) {
		for nodeID, status := range NodeLiningStatuses(db) {
			if status == governance.LiningDiverged {
				hidden = append(hidden, nodeID)
			}
		}
	}
	// notHidden is a NOT IN over the hidden patches, appending their ids as
	// it is written, so call it where its placeholders fall in the query.
	notHidden := func(column string) string {
		if len(hidden) == 0 {
			return "1 = 1"
		}
		args = append(args, hidden...)
		return column + " NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(hidden)), ",") + ")"
	}
	conditions = append(conditions, notHidden("e.node_id"))

	if tagID != "" {
		args = append(args, tagID)
		own := `EXISTS (SELECT 1 FROM node_tags nt WHERE nt.node_id = e.node_id AND nt.tag_id = ?)`
		args = append(args, tagID)
		linked := `EXISTS (
			SELECT 1 FROM event_links el
			JOIN nodes ln ON ln.id = el.node_id
			JOIN node_tags lt ON lt.node_id = el.node_id AND lt.tag_id = ?
			WHERE el.event_id = e.id AND el.status = 'confirmed'
			  AND ln.visibility = 'public' AND ln.status IN ('active','unclaimed')
			  AND ln.removed_at IS NULL AND ` + notHidden("el.node_id") + `)`
		conditions = append(conditions, "("+own+" OR "+linked+")")
	}

	args = append(args, feedMaxEvents)
	return scanFeedEvents(db,
		`SELECT e.id, `+feedTitleSQL+`, e.description, e.location, e.latitude, e.longitude,
		 e.starts_at, e.ends_at, COALESCE(e.event_url,''), n.slug, n.name, e.created_at, e.updated_at
		 FROM events e JOIN nodes n ON e.node_id = n.id
		 WHERE `+strings.Join(conditions, " AND ")+`
		 ORDER BY e.starts_at, e.id LIMIT ?`, args...)
}

// approvedTag resolves a tag feed's path value to an approved tag. A
// pending or rejected tag is not vocabulary yet (docs/adr/114), so it
// answers exactly as a word nobody has used.
func approvedTag(db *database.DB, raw string) (id, name string, ok bool) {
	name = normalizeTagName(raw)
	if name == "" {
		return "", "", false
	}
	if err := db.QueryRow(
		"SELECT id, name FROM tags WHERE name = ? COLLATE NOCASE AND status = 'approved'", name,
	).Scan(&id, &name); err != nil {
		return "", "", false
	}
	return id, name, true
}

// QuiltICSFeed handles GET /api/v1/events.ics: every public event on the
// quilt, as anyone signed out would list them.
func QuiltICSFeed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		events, err := discoveryFeedEvents(db, "")
		if err != nil {
			http.Error(w, "feed unavailable", http.StatusInternalServerError)
			return
		}
		writeICS(w, r, cfg, cfg.Instance.Name, events, true, false)
	}
}

// QuiltRSSFeed handles GET /api/v1/events.rss: the same events as
// QuiltICSFeed, for feed readers.
func QuiltRSSFeed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		events, err := discoveryFeedEvents(db, "")
		if err != nil {
			http.Error(w, "feed unavailable", http.StatusInternalServerError)
			return
		}
		writeRSS(w, r, cfg, rssChannel{
			Title:       "Events on " + cfg.Instance.Name,
			Link:        weblink.Absolute(cfg.Instance.Domain, weblink.Events()),
			Description: "Public events from every patch on " + cfg.Instance.Name,
		}, events)
	}
}

// TagICSFeed handles GET /api/v1/tags/{name}/events.ics: the public events
// of public patches wearing an approved tag.
func TagICSFeed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tagID, tagName, ok := approvedTag(db, r.PathValue("name"))
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		events, err := discoveryFeedEvents(db, tagID)
		if err != nil {
			http.Error(w, "feed unavailable", http.StatusInternalServerError)
			return
		}
		writeICS(w, r, cfg, cfg.Instance.Name+": "+tagName, events, true, false)
	}
}

// TagRSSFeed handles GET /api/v1/tags/{name}/events.rss.
func TagRSSFeed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tagID, tagName, ok := approvedTag(db, r.PathValue("name"))
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		events, err := discoveryFeedEvents(db, tagID)
		if err != nil {
			http.Error(w, "feed unavailable", http.StatusInternalServerError)
			return
		}
		writeRSS(w, r, cfg, rssChannel{
			Title:       tagName + " events on " + cfg.Instance.Name,
			Link:        weblink.Absolute(cfg.Instance.Domain, weblink.Events()),
			Description: "Public events from patches tagged " + tagName + " on " + cfg.Instance.Name,
		}, events)
	}
}

// PersonalICSFeed handles GET /api/v1/feeds/{secret}/events.ics — one
// calendar of every event a person can see across the patches they
// belong to or follow, on this instance (docs/adr/031). The secret in
// the URL is the whole credential (calendar apps can't send cookies);
// it is stored hashed and regenerable, and grants nothing but this read.
func PersonalICSFeed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := r.PathValue("secret")
		if len(secret) < 32 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var userID string
		err := db.QueryRow(
			`SELECT id FROM users WHERE feed_secret_hash = ? AND suspended_at IS NULL`,
			auth.HashToken(secret),
		).Scan(&userID)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		since := clock.Format(time.Now().Add(-feedWindowBack))
		// Public events from every patch the person has a relationship
		// with — including confirmed event links (docs/adr/032), so a
		// followed band's linked gig lands here too. A non-public event
		// only on the strength of a relationship with the event's own
		// patch, and only as far as its tier reaches that relationship;
		// a link never widens visibility.
		//
		// EXISTS rather than a JOIN, as ListEvents' scope=my is, because
		// there is a second way in that has no membership row to join: an
		// event the person marked as going, while they can still read it
		// (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md).
		goingCond, goingArgs := goingOnOwnCalendarSQL("e", &model.User{ID: userID})
		feedArgs := append([]any{userID}, goingArgs...)
		feedArgs = append(feedArgs, since, feedMaxEvents)
		events, err := scanFeedEvents(db,
			`SELECT e.id, `+feedTitleSQL+`, e.description, e.location, e.latitude, e.longitude,
			 e.starts_at, e.ends_at, COALESCE(e.event_url,''), n.slug, n.name, e.created_at, e.updated_at
			 FROM events e
			 JOIN nodes n ON e.node_id = n.id
			 WHERE e.status = 'active' AND e.removed_at IS NULL AND n.removed_at IS NULL
			 AND n.status IN ('active','unclaimed')
			 AND (EXISTS (
			   SELECT 1 FROM memberships m
			   WHERE m.user_id = ? AND m.status = 'active'
			   AND (m.node_id = e.node_id OR EXISTS (
			      SELECT 1 FROM event_links el WHERE el.event_id = e.id
			      AND el.node_id = m.node_id AND el.status = 'confirmed'))
			   AND `+eventVisibleToMatchedMembership("m", "e", "n")+`) OR `+goingCond+`)
			 AND e.starts_at >= ?
			 ORDER BY e.starts_at LIMIT ?`, feedArgs...)
		if err != nil {
			http.Error(w, "feed unavailable", http.StatusInternalServerError)
			return
		}
		writeICS(w, r, cfg, "My Quilt — "+cfg.Instance.Name, events, false, false)
	}
}

// FeedSecretStatus handles GET /api/v1/users/me/feed-secret.
func FeedSecretStatus(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		var hash *string
		if err := db.QueryRow(`SELECT feed_secret_hash FROM users WHERE id = ?`, user.ID).Scan(&hash); err != nil {
			log.Printf("feeds: lookup feed secret for %s: %v", user.ID, err)
		}
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]bool{"enabled": hash != nil})
	}
}

// GenerateFeedSecret handles POST /api/v1/users/me/feed-secret: create
// or replace the personal feed secret. The URL is shown once — only the
// hash is stored — and regenerating revokes the old URL.
func GenerateFeedSecret(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			http.Error(w, `{"error":"failed to generate feed secret"}`, http.StatusInternalServerError)
			return
		}
		secret := hex.EncodeToString(raw)
		if _, err := db.Exec(`UPDATE users SET feed_secret_hash = ? WHERE id = ?`, auth.HashToken(secret), user.ID); err != nil {
			http.Error(w, `{"error":"failed to generate feed secret"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEvent(db, user.ID, "feed_secret.generate", "user", user.ID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{
			"url": "https://" + cfg.Instance.Domain + "/api/v1/feeds/" + secret + "/events.ics",
		})
	}
}

// DeleteFeedSecret handles DELETE /api/v1/users/me/feed-secret.
func DeleteFeedSecret(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		if _, err := db.Exec(`UPDATE users SET feed_secret_hash = NULL WHERE id = ?`, user.ID); err != nil {
			http.Error(w, `{"error":"failed to disable feed"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEvent(db, user.ID, "feed_secret.delete", "user", user.ID, "{}", clientIP(r))
		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}
