package eventsource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sync"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/atproto"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// Source is one event_sources row, loaded fresh at sync time. It also
// carries an aggregator row where the two overlap, so the fetch-and-
// detect path can serve both (docs/adr/056).
type Source struct {
	ID            string
	NodeID        string
	Type          string
	URL           string
	AddedBy       string
	Etag          sql.NullString
	LastModified  sql.NullString
	LastSuccessAt sql.NullString
	// AggregatorID and NameKey make this row a crosswalk entry rather
	// than a feed of its own: its items come from the aggregator's
	// cached listings under NameKey, and it never fetches anything.
	AggregatorID sql.NullString
	NameKey      sql.NullString
	// Suggests routes into the patch's review queue rather than
	// publishing (docs/adr/056). The patch opened its door to
	// suggestions; it did not adopt the feed.
	Suggests bool
	// Zone is what a time in this feed means when the feed itself does
	// not say: the patch's zone, else the instance's (docs/adr/045).
	// Resolved once when the source is loaded, so the whole sync reads
	// one answer.
	Zone *time.Location
	// LocalTimeStampedUTC marks a publisher that emits the venue's wall
	// clock as though it were UTC (docs/adr/073). Set by whoever attached
	// the source, because only a person comparing the markup against the
	// page can tell — the feed's own offset is internally consistent and
	// simply wrong.
	LocalTimeStampedUTC bool
	// Visibility is the tier this feed's events are born at
	// (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-
	// patch-allows.md). Applied at INSERT and nowhere else, which is a
	// deliberate departure from the docs/adr/079 habit of letting a feed
	// refill every field it owns: the feed owns the show, not who on this
	// quilt may read about it. So a tier changed on one event sticks
	// across every later sync, and changing the source's default moves
	// only the rows that arrive after it.
	Visibility string
}

// sourceLocks serializes syncs per source: the hourly worker and a
// manual "sync now" must not reconcile the same feed concurrently.
// Single-process by design, so an in-process mutex is the whole story.
var sourceLocks sync.Map

// Sync fetches one source and reconciles its events. Every mutation
// path honors docs/adr/031: a failed fetch records itself on the source
// and touches no events; only a successful parse may insert, update, or
// delete. The first successful sync is silent; later syncs announce new
// events exactly like a directly posted one.
func Sync(ctx context.Context, db *database.DB, notifier *notifications.Notifier, sourceID string) (err error) {
	defer recoverSync("sync", sourceID, &err, func(e error) { recordFailure(db, sourceID, e) })
	mu, _ := sourceLocks.LoadOrStore(sourceID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()

	var src Source
	var zoneName string
	err = db.QueryRow(
		`SELECT s.id, s.node_id, s.type, s.url, s.added_by, s.etag, s.last_modified,
		 s.last_success_at, s.aggregator_id, s.name_key, s.suggests,
		 s.local_time_stamped_utc, s.visibility, COALESCE(NULLIF(n.timezone,''), ?)
		 FROM event_sources s JOIN nodes n ON n.id = s.node_id WHERE s.id = ?`,
		settings.EffectiveTimezone(db), sourceID,
	).Scan(&src.ID, &src.NodeID, &src.Type, &src.URL, &src.AddedBy,
		&src.Etag, &src.LastModified, &src.LastSuccessAt,
		&src.AggregatorID, &src.NameKey, &src.Suggests,
		&src.LocalTimeStampedUTC, &src.Visibility, &zoneName)
	if err != nil {
		return fmt.Errorf("load source: %w", err)
	}
	src.Zone = loadZone(zoneName)

	items, result, err := loadItems(ctx, db, &src)
	if err != nil {
		recordFailure(db, src.ID, err)
		return err
	}
	// After every parser, so the correction reads the same whichever
	// format the feed turned out to be — and after a crosswalk entry's
	// cached listings too, since a publisher's defect belongs to the
	// publisher rather than to the shape it publishes in.
	if src.LocalTimeStampedUTC {
		items = correctStampedUTC(items, src.Zone)
	}
	if result.NotModified {
		recordSuccess(db, src.ID, src.Etag.String, src.LastModified.String)
		return nil
	}

	if err := reconcile(db, notifier, &src, items); err != nil {
		recordFailure(db, src.ID, err)
		return err
	}
	recordSuccess(db, src.ID, result.Etag, result.LastModified)
	return nil
}

// loadItems supplies a source's desired items. A crosswalk entry takes
// them from the aggregator's cached listings and fetches nothing — the
// aggregator already fetched, once, for all of its entries
// (docs/adr/056). Everything else fetches its own feed, and a successful
// type detection is persisted so later syncs skip the probes.
func loadItems(ctx context.Context, db *database.DB, src *Source) ([]Item, *fetchResult, error) {
	if src.AggregatorID.Valid {
		items, err := listingsFor(db, src.AggregatorID.String, src.NameKey.String)
		if err != nil {
			return nil, nil, err
		}
		return items, &fetchResult{}, nil
	}

	declaredType, declaredURL := src.Type, src.URL
	items, result, err := loadItemsFor(ctx, src)
	if err != nil {
		return nil, nil, err
	}
	if src.Type != declaredType || src.URL != declaredURL {
		if _, err := db.Exec(
			`UPDATE event_sources SET type = ?, url = ?, updated_at = ? WHERE id = ?`,
			src.Type, src.URL, nowStamp(), src.ID,
		); err != nil {
			if src.URL != declaredURL && isUniqueViolation(err) {
				return nil, nil, fmt.Errorf("this news feed points at %s, which is already attached to this patch", src.URL)
			}
			return nil, nil, fmt.Errorf("persist detected type: %w", err)
		}
	}
	return items, result, nil
}

// loadItemsFor fetches and parses according to src.Type. An 'ics' source
// whose document doesn't parse gets one shot at being read as The Events
// Calendar's list export, as schema.org markup, and then as a Squarespace
// events page — "paste the calendar's
// address" shouldn't require knowing which kind of address it is. A
// successful detection is written to src.Type; persisting it belongs to
// the caller, because sources and aggregators keep it in different
// tables.
func loadItemsFor(ctx context.Context, src *Source) ([]Item, *fetchResult, error) {
	now := time.Now().UTC()

	if src.Type == "squarespace" {
		jsonURL, err := squarespaceJSONURL(src.URL)
		if err != nil {
			return nil, nil, err
		}
		result, err := fetchFeed(ctx, jsonURL, src.Etag.String, src.LastModified.String)
		if err != nil || result.NotModified {
			return nil, result, err
		}
		items, err := ParseSquarespace(result.Body, now, src.URL)
		if err != nil {
			return nil, nil, err
		}
		return items, result, nil
	}

	// An atproto source names a repository, not a document: resolve the
	// DID to its PDS and read one collection (docs/adr/064). No
	// conditional GET — listRecords carries no etag — so this refetches
	// in full each cycle, which a venue-sized collection can afford.
	if src.Type == "atproto" {
		did, collection, err := atproto.ParseATURI(src.URL)
		if err != nil {
			return nil, nil, err
		}
		res := atprotoResolver()
		doc, err := res.ResolveDoc(did)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve %s: %w", did, err)
		}
		pds, err := doc.PDSEndpoint()
		if err != nil {
			return nil, nil, err
		}
		records, err := res.ListRecords(pds, did, collection)
		if err != nil {
			return nil, nil, err
		}
		items, err := ParseATProtoEvents(records, now)
		if err != nil {
			return nil, nil, err
		}
		return items, &fetchResult{}, nil
	}

	if src.Type == "tribe" {
		listURL, err := tribeListURL(src.URL)
		if err != nil {
			return nil, nil, err
		}
		result, err := fetchFeed(ctx, listURL, src.Etag.String, src.LastModified.String)
		if err != nil || result.NotModified {
			return nil, result, err
		}
		items, err := ParseICS(result.Body, now, src.Zone)
		if err != nil {
			return nil, nil, err
		}
		return items, result, nil
	}

	if src.Type == "jsonld" {
		result, err := fetchFeed(ctx, src.URL, src.Etag.String, src.LastModified.String)
		if err != nil || result.NotModified {
			return nil, result, err
		}
		items, err := ParseJSONLD(result.Body, now, src.Zone)
		if err != nil {
			return nil, nil, err
		}
		return items, result, nil
	}

	result, err := fetchFeed(ctx, src.URL, src.Etag.String, src.LastModified.String)
	if err != nil || result.NotModified {
		return nil, result, err
	}
	items, icsErr := ParseICS(result.Body, now, src.Zone)
	if icsErr == nil {
		return items, result, nil
	}

	// A news feed is never read as one (docs/adr/031). It is followed,
	// once, to the site it names, and if that site has a calendar the
	// site becomes this source's address — so the address on file is the
	// one actually fetched, and later syncs read it by its detected type
	// (docs/adr/2026-12-08-a-news-feed-points-at-its-calendar.md).
	if site, isFeed := newsFeedSite(src.URL, result.Body); isFeed {
		if site == "" {
			return nil, nil, &NewsFeedError{}
		}
		siteResult, err := fetchFeed(ctx, site, "", "")
		if err != nil || siteResult.NotModified {
			return nil, nil, &NewsFeedError{Site: site}
		}
		onSite := *src
		onSite.URL = site
		if siteItems, err := ParseICS(siteResult.Body, now, src.Zone); err == nil {
			onSite.Type = "ics"
			*src = onSite
			return siteItems, siteResult, nil
		}
		if _, alsoFeed := newsFeedSite(site, siteResult.Body); alsoFeed {
			return nil, nil, &NewsFeedError{Site: site}
		}
		siteItems, pageResult, err := detectPage(ctx, &onSite, siteResult, now)
		if err != nil {
			return nil, nil, &NewsFeedError{Site: site}
		}
		*src = onSite
		return siteItems, pageResult, nil
	}

	items, pageResult, err := detectPage(ctx, src, result, now)
	if err != nil {
		// The admin pasted something that claimed to be a calendar, and
		// the ICS failure is the story they need.
		return nil, nil, icsErr
	}
	return items, pageResult, nil
}

// detectPage reads a fetched document that is not ICS as one of the page
// kinds Patchwork knows, writing the kind it found to src.Type. Any
// failure is errNotACalendarPage; the caller decides what to report.
func detectPage(ctx context.Context, src *Source, result *fetchResult, now time.Time) ([]Item, *fetchResult, error) {
	// Not ICS, but The Events Calendar's: its list export is the whole
	// calendar, which beats any markup on one page of it, so it goes
	// before the JSON-LD probe.
	if looksLikeTribe(src.URL, result.Body) {
		if listURL, err := tribeListURL(src.URL); err == nil {
			if tResult, err := fetchFeed(ctx, listURL, "", ""); err == nil && !tResult.NotModified {
				if tItems, err := ParseICS(tResult.Body, now, src.Zone); err == nil {
					src.Type = "tribe"
					return tItems, tResult, nil
				}
			}
		}
	}

	// Not ICS. The page is already in hand, so the JSON-LD probe is
	// free: any schema.org Event markup makes this a jsonld source.
	if ldItems, ldErr := ParseJSONLD(result.Body, now, src.Zone); ldErr == nil {
		src.Type = "jsonld"
		return ldItems, result, nil
	}

	// Still unknown — probe the Squarespace JSON view once.
	jsonURL, err := squarespaceJSONURL(src.URL)
	if err != nil {
		return nil, nil, errNotACalendarPage
	}
	ssResult, err := fetchFeed(ctx, jsonURL, "", "")
	if err != nil || ssResult.NotModified {
		return nil, nil, errNotACalendarPage
	}
	ssItems, err := ParseSquarespace(ssResult.Body, now, src.URL)
	if err != nil {
		return nil, nil, errNotACalendarPage
	}
	src.Type = "squarespace"
	return ssItems, ssResult, nil
}

// errNotACalendarPage never reaches anybody: each caller of detectPage
// replaces it with the error that describes what was pasted.
var errNotACalendarPage = errors.New("no calendar on this page")

// recoverSync is deferred first in Sync and SyncAggregator, so a panic
// anywhere under one source's sync becomes the error that sync returns:
// recorded on the row for the admin, logged with its stack for the
// operator, and fatal to nothing. It guards every caller at once. The
// hourly worker (worker.go) is the one whose loop a panic would end for
// good, but the `go eventsource.Sync(...)` a handler starts after
// attaching runs outside net/http's recovery too, and either would take
// the process with it. The decoder panic this was written for is now
// an error at decodeICS; this is for the next one.
//
// It must be the deferred call itself (recover only works there), and
// it must be deferred before the per-source lock so the lock is
// released first.
func recoverSync(what, id string, err *error, record func(error)) {
	r := recover()
	if r == nil {
		return
	}
	*err = fmt.Errorf("%s %s: panic: %v", what, id, r)
	log.Printf("eventsource: %v\n%s", *err, debug.Stack())
	record(*err)
}

func nowStamp() string {
	return clock.Now()
}

func recordFailure(db *database.DB, sourceID string, cause error) {
	msg := cause.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, err := db.Exec(
		`UPDATE event_sources SET status = 'error', last_fetch_at = ?, last_error = ?, updated_at = ? WHERE id = ?`,
		nowStamp(), msg, nowStamp(), sourceID,
	)
	if err != nil {
		log.Printf("eventsource: record failure for %s: %v", sourceID, err)
	}
}

func recordSuccess(db *database.DB, sourceID, etag, lastModified string) {
	now := nowStamp()
	_, err := db.Exec(
		`UPDATE event_sources SET status = 'ok', last_fetch_at = ?, last_success_at = ?,
		 last_error = NULL, etag = ?, last_modified = ?, updated_at = ? WHERE id = ?`,
		now, now, nullable(etag), nullable(lastModified), now, sourceID,
	)
	if err != nil {
		log.Printf("eventsource: record success for %s: %v", sourceID, err)
	}
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type existingEvent struct {
	ID          string
	Title       string
	Description string
	Location    string
	Latitude    *float64
	Longitude   *float64
	StartsAt    string
	EndsAt      *string
	// EventURL is the feed's own page for this listing (docs/adr/079).
	// Part of what the source is authoritative about, so a venue moving a
	// show to a new ticket link propagates like a retitle does.
	EventURL string
	// Removed marks a soft-removed (moderated) row. It still occupies
	// the source-identity unique index, so the reconciler must see it —
	// and must leave it alone: moderation outranks the feed.
	Removed bool
}
