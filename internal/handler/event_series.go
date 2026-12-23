package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/eventsource"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// materializeNow is the instant a save measures the 90-day horizon from
// when it puts a series' dates on the calendar. A variable because the tests
// count those dates: on the real clock, a run on the one weekday whose
// horizon ends on the series' own weekday counted one more or one fewer,
// depending on the hour. Nothing outside a test replaces it.
var materializeNow = time.Now

// Repeating events
// (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
//
// A series is made through the same door as an event — POST /api/v1/events
// with a `repeat` — because to the person at the form it is an event that
// happens to repeat. What it leaves behind is a rule and real `events`
// rows, so the three routes here are only for the rule: read it to edit
// it, change it, end it. One date of a series is changed or removed
// through the ordinary event routes, and doing either takes that date out
// of the series.

// maxSeriesDuration bounds one occurrence. A series whose occurrences
// outlast its own interval is a mistake at the form, not a festival.
const maxSeriesDuration = 7 * 24 * time.Hour

const suggestionRepeatsMessage = "a suggested event is one date. A repeating event is made by the patch's own members and admins"

// seriesInput is what a new series is made from: an event's fields, plus
// the rule. CreateEvent has already validated everything but the rule and
// the times.
type seriesInput struct {
	NodeID      string
	Title       string
	Description string
	Location    string
	StartsAt    string
	EndsAt      *string
	Timezone    string
	Visibility  string
	ImageURL    string
	ImageAlt    string
	EventURL    string
	AIUse       *string
	ImageAI     *string
	Admission   *string
	Rule        eventsource.Rule
}

// seriesZone resolves the zone a series on this patch keeps time in: its
// own, else the patch's, else the instance's (docs/adr/045).
func seriesZone(db *database.DB, nodeID, own string) *time.Location {
	name := strings.TrimSpace(own)
	if name == "" {
		// A patch that cannot be read falls through to the instance's
		// zone, which is where an unset one lands anyway.
		_ = db.QueryRow(`SELECT COALESCE(NULLIF(timezone,''), '') FROM nodes WHERE id = ?`, nodeID).Scan(&name)
	}
	if name == "" {
		name = settings.EffectiveTimezone(db)
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return time.UTC
}

// seriesTimes reads a start and an optional end into the first occurrence
// (in the series' zone) and how long each one lasts.
func seriesTimes(startsAt string, endsAt *string, zone *time.Location) (time.Time, time.Duration, string) {
	start, err := clock.Parse(strings.TrimSpace(startsAt))
	if err != nil {
		return time.Time{}, 0, "starts_at must be a time, like 2027-04-06T23:00:00.000Z"
	}
	var duration time.Duration
	if endsAt != nil && strings.TrimSpace(*endsAt) != "" {
		end, err := clock.Parse(strings.TrimSpace(*endsAt))
		if err != nil {
			return time.Time{}, 0, "ends_at must be a time, like 2027-04-07T01:00:00.000Z"
		}
		duration = end.Sub(start)
		if duration <= 0 {
			return time.Time{}, 0, "a repeating event has to end after it starts"
		}
		if duration > maxSeriesDuration {
			return time.Time{}, 0, "one date of a repeating event can last a week at most"
		}
	}
	return start.In(zone), duration, ""
}

// createEventSeries makes a series and its first occurrences in one
// transaction and returns the first occurrence's id. A rule that would
// put nothing on the calendar is refused rather than stored: a series
// with no dates is a promise with nothing behind it (docs/adr/049).
func createEventSeries(db *database.DB, user *model.User, in seriesInput) (firstEventID string, status int, msg string) {
	zone := seriesZone(db, in.NodeID, in.Timezone)
	start, duration, bad := seriesTimes(in.StartsAt, in.EndsAt, zone)
	if bad != "" {
		return "", http.StatusBadRequest, bad
	}
	rule, err := in.Rule.Normalize(start)
	if err != nil {
		return "", http.StatusBadRequest, err.Error()
	}
	ruleJSON, _ := json.Marshal(rule)
	instanceZone := settings.EffectiveTimezone(db)

	tx, err := db.Begin()
	if err != nil {
		return "", http.StatusInternalServerError, "failed to create event"
	}
	defer func() { _ = tx.Rollback() }()

	id := auth.NewUUIDv7()
	if _, err := tx.Exec(
		`INSERT INTO event_series (id, node_id, created_by, rule, starts_at, duration_seconds, timezone,
		 title, description, location, visibility, image_url, image_alt, event_url, ai_use, image_ai, admission)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.NodeID, user.ID, string(ruleJSON), clock.Format(start), int64(duration/time.Second),
		nullableZone(in.Timezone), in.Title, in.Description, in.Location, in.Visibility,
		strings.TrimSpace(in.ImageURL), strings.TrimSpace(in.ImageAlt), strings.TrimSpace(in.EventURL),
		in.AIUse, in.ImageAI, in.Admission,
	); err != nil {
		return "", http.StatusInternalServerError, "failed to create event"
	}
	s, err := eventsource.LoadSeries(tx, id, instanceZone)
	if err != nil {
		return "", http.StatusInternalServerError, "failed to create event"
	}
	added, err := s.Materialize(tx, materializeNow())
	if err != nil {
		return "", http.StatusInternalServerError, "failed to create event"
	}
	if added == 0 {
		return "", http.StatusBadRequest, "that would put nothing on the calendar in the next 90 days. Check the first and last dates"
	}
	if err := tx.QueryRow(
		`SELECT id FROM events WHERE series_id = ? ORDER BY starts_at LIMIT 1`, id,
	).Scan(&firstEventID); err != nil {
		return "", http.StatusInternalServerError, "failed to create event"
	}
	if err := tx.Commit(); err != nil {
		return "", http.StatusInternalServerError, "failed to create event"
	}
	auth.LogAuditEventJSON(db, user.ID, "event_series.create", "event_series", id,
		map[string]any{"freq": rule.Freq, "occurrences": added}, "")
	return firstEventID, 0, ""
}

// loadEventRow reads one event as the write paths answer with it.
func loadEventRow(db *database.DB, id string) (model.Event, error) {
	var e model.Event
	err := db.QueryRow(
		`SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, `+eventZoneSQL+` AS timezone, e.recurrence, e.visibility, COALESCE(e.image_url,''), COALESCE(e.image_alt,''), e.ai_use, e.image_ai, COALESCE(e.event_url,''), e.admission, e.status, e.series_id, e.created_at, e.updated_at
		 FROM events e JOIN nodes n ON e.node_id = n.id WHERE e.id = ?`, settings.EffectiveTimezone(db), id,
	).Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Timezone, &e.Recurrence, &e.Visibility, &e.ImageURL, &e.ImageAlt, &e.AIUse, &e.ImageAI, &e.EventURL, &e.Admission, &e.Status, &e.SeriesID, &e.CreatedAt, &e.UpdatedAt)
	return e, err
}

// eventRepeat is the rule behind an event, for the event page to say
// "repeats every week on Tuesday". nil for an ordinary event. Read
// without a gate of its own: the caller has already decided this viewer
// may read the event, and how an event repeats is no more private than
// when it is.
func eventRepeat(db *database.DB, eventID string) (*string, *eventsource.Rule) {
	var seriesID *string
	var ruleJSON *string
	if err := db.QueryRow(
		`SELECT e.series_id, s.rule FROM events e LEFT JOIN event_series s ON s.id = e.series_id WHERE e.id = ?`,
		eventID,
	).Scan(&seriesID, &ruleJSON); err != nil || seriesID == nil || ruleJSON == nil {
		return nil, nil
	}
	var rule eventsource.Rule
	if json.Unmarshal([]byte(*ruleJSON), &rule) != nil {
		return seriesID, nil
	}
	return seriesID, &rule
}

// listRepeats is all a list row says about a repeating event: that it
// repeats, by the week or by the month, and every how many. It carries no
// series id, no weekdays and no last date, so a list still cannot address
// or reconstruct a rule (docs/adr/2026-12-09-a-list-row-may-say-it-repeats.md).
type listRepeats struct {
	// Freq is "weekly" or "monthly". Both monthly shapes read as monthly.
	Freq string `json:"freq"`
	// Interval is every N weeks or months, always at least 1.
	Interval int `json:"interval"`
}

// listRepeatsSQL selects the rule a list row still follows, NULL for
// every other event. It reads the row's own series_id, which an edit of
// one date, an ended series and a detach all clear, and which an imported
// event never has: nothing here infers a repeat from a title or a feed.
// A scalar subquery rather than a JOIN so no condition written against
// the list's other tables can become ambiguous.
const listRepeatsSQL = `(SELECT es.rule FROM event_series es WHERE es.id = e.series_id) AS series_rule`

// listRepeatsOf reads a stored rule down to what a row may say. A rule
// that does not parse, or names a shape this does not know, says nothing.
func listRepeatsOf(ruleJSON *string) *listRepeats {
	if ruleJSON == nil {
		return nil
	}
	var rule eventsource.Rule
	if json.Unmarshal([]byte(*ruleJSON), &rule) != nil {
		return nil
	}
	out := listRepeats{Interval: rule.Interval}
	if out.Interval < 1 {
		out.Interval = 1
	}
	switch rule.Freq {
	case "weekly":
		out.Freq = "weekly"
	case "monthly_date", "monthly_weekday":
		out.Freq = "monthly"
	default:
		return nil
	}
	return &out
}

// leaveSeries takes one event out of its series and remembers the date,
// so the rule does not put a second copy back beside it. Called when a
// date is edited on its own or deleted: either way that date has stopped
// being what the rule says.
func leaveSeries(db *database.DB, eventID, seriesID, occurrence string, detach bool) error {
	if _, err := db.Exec(
		`INSERT OR IGNORE INTO event_series_skips (series_id, occurrence) VALUES (?, ?)`,
		seriesID, occurrence,
	); err != nil {
		return err
	}
	if !detach {
		return nil
	}
	_, err := db.Exec(`UPDATE events SET series_id = NULL, series_occurrence = '' WHERE id = ?`, eventID)
	return err
}

// seriesEditable is who may make, change or end a series on a patch: the
// people who could edit every one of its dates. On an active patch that
// is an admin of it, or the member who made the series. On an unclaimed
// one it is the trusted contributor who made it, or an instance admin.
//
// The instance admin is named only under `unclaimed`, and that is the
// whole of docs/adr/115 as it applies here: reach into a patch is
// custody, held while the patch has no admin of its own. A series is
// standing machinery on a calendar, so it is not handed to somebody with
// no role on a patch that has people to answer for it. There is no review
// door either: a suggestion is never a series.
//
// A trusted contributor the patch's own admins named is not that somebody:
// the patch gave them standing on its calendar, which is what decision 10
// of the repeating-events record asks for
// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
func seriesEditable(db *database.DB, user *model.User, nodeID, createdBy string) bool {
	var nodeStatus string
	if err := db.QueryRow("SELECT status FROM nodes WHERE id = ?", nodeID).Scan(&nodeStatus); err != nil {
		return false
	}
	isCreator := user.ID == createdBy
	switch nodeStatus {
	case "active":
		return userHasNodeRole(db, user.ID, nodeID, "admin") ||
			(isCreator && userHasNodeRole(db, user.ID, nodeID, "member")) ||
			(isCreator && userTrustedByPatch(db, user, nodeID))
	case "unclaimed":
		return user.ActsAsInstanceAdmin() || (isCreator && userTrustedOn(db, user, nodeID))
	}
	return false
}

// seriesPayload is a series as its edit form reads it. The times are the
// first occurrence's, which is what the form's two boxes mean.
type seriesPayload struct {
	ID          string           `json:"id"`
	NodeID      string           `json:"node_id"`
	NodeSlug    string           `json:"node_slug"`
	NodeName    string           `json:"node_name"`
	NodeStatus  string           `json:"node_status"`
	CreatedBy   string           `json:"created_by"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Location    string           `json:"location"`
	StartsAt    string           `json:"starts_at"`
	EndsAt      *string          `json:"ends_at"`
	Timezone    string           `json:"timezone"`
	Visibility  string           `json:"visibility"`
	ImageURL    string           `json:"image_url"`
	ImageAlt    string           `json:"image_alt"`
	EventURL    string           `json:"event_url"`
	AIUse       *string          `json:"ai_use"`
	ImageAI     *string          `json:"image_ai"`
	Admission   *string          `json:"admission"`
	Repeat      eventsource.Rule `json:"repeat"`
	// NextEventID is the next date still following the series, so the
	// form has somewhere to land after a save. Empty when none is left.
	NextEventID string `json:"next_event_id"`
}

func buildSeriesPayload(db *database.DB, s *eventsource.Series) seriesPayload {
	p := seriesPayload{
		ID: s.ID, NodeID: s.NodeID, CreatedBy: s.CreatedBy, Title: s.Title,
		Description: s.Description, Location: s.Location, StartsAt: s.StartsAt,
		Timezone: s.Zone.String(), Visibility: s.Visibility, ImageURL: s.ImageURL,
		ImageAlt: s.ImageAlt, EventURL: s.EventURL, AIUse: s.AIUse, ImageAI: s.ImageAI,
		Admission: s.Admission,
		Repeat:    s.Rule,
	}
	if s.Duration > 0 {
		if start, err := clock.Parse(s.StartsAt); err == nil {
			end := clock.Format(start.Add(s.Duration))
			p.EndsAt = &end
		}
	}
	// Both are for the form's convenience: where to go back to, and what
	// to call it. A save that worked is not failed over either.
	_ = db.QueryRow(`SELECT slug, name, status FROM nodes WHERE id = ?`, s.NodeID).Scan(&p.NodeSlug, &p.NodeName, &p.NodeStatus)
	_ = db.QueryRow(
		`SELECT id FROM events WHERE series_id = ? AND removed_at IS NULL AND starts_at >= ?
		 ORDER BY starts_at LIMIT 1`, s.ID, time.Now().UTC().Format(time.RFC3339),
	).Scan(&p.NextEventID)
	return p
}

// loadEditableSeries is the gate all three routes share. A series the
// caller may not edit is a 404, not a 403: it has no public address and
// no page, so there is nothing to be refused entry to.
func loadEditableSeries(w http.ResponseWriter, r *http.Request, db *database.DB) (*eventsource.Series, *model.User, bool) {
	user := middleware.UserFromContext(r.Context())
	s, err := eventsource.LoadSeries(db, r.PathValue("id"), settings.EffectiveTimezone(db))
	if err != nil || user == nil || !seriesEditable(db, user, s.NodeID, s.CreatedBy) {
		http.Error(w, `{"error":"repeating event not found"}`, http.StatusNotFound)
		return nil, nil, false
	}
	// A series the patch's admins have moved inside the room is not read or
	// changed on the patch's grant, which opens the calendar and not the
	// room. The same 404: to this caller it has no address.
	if s.Visibility != "public" && postsOnPatchGrant(db, user, s.NodeID) {
		http.Error(w, `{"error":"repeating event not found"}`, http.StatusNotFound)
		return nil, nil, false
	}
	return s, user, true
}

// GetEventSeries handles GET /api/v1/event-series/{id}.
func GetEventSeries(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, _, ok := loadEditableSeries(w, r, db)
		if !ok {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(buildSeriesPayload(db, s))
	}
}

// UpdateEventSeries handles PATCH /api/v1/event-series/{id}: change the
// rule or what every date says. It rewrites the dates that still follow
// the series and have not started; see eventsource.Series.Reconcile for
// what it leaves alone.
func UpdateEventSeries(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, user, ok := loadEditableSeries(w, r, db)
		if !ok {
			return
		}
		var req map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		text := func(key string, into *string) {
			if raw, present := req[key]; present {
				v, _ := raw.(string)
				*into = v
			}
		}
		text("title", &s.Title)
		text("description", &s.Description)
		text("location", &s.Location)
		text("image_url", &s.ImageURL)
		text("image_alt", &s.ImageAlt)
		text("event_url", &s.EventURL)
		s.Title = strings.TrimSpace(s.Title)
		s.ImageURL, s.ImageAlt, s.EventURL = strings.TrimSpace(s.ImageURL), strings.TrimSpace(s.ImageAlt), strings.TrimSpace(s.EventURL)
		if s.Title == "" {
			writeJSONError(w, http.StatusBadRequest, "title is required")
			return
		}
		if msg := validateImageRef(s.ImageURL, s.ImageAlt); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		if msg := validateEventURL(s.EventURL); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		if raw, present := req["visibility"]; present {
			v, _ := raw.(string)
			if !validEventVisibility(v) {
				writeJSONError(w, http.StatusBadRequest, badVisibilityMessage)
				return
			}
			if v != "public" && postsOnPatchGrant(db, user, s.NodeID) {
				writeJSONError(w, http.StatusForbidden, trustedEventIsPublicMessage)
				return
			}
			s.Visibility = v
		}
		if raw, present := req["timezone"]; present {
			tz, _ := raw.(string)
			tz = strings.TrimSpace(tz)
			if tz != "" && !settings.ValidTimezone(tz) {
				writeJSONError(w, http.StatusBadRequest, settings.BadTimezoneMessage)
				return
			}
			s.Timezone = tz
		}

		// Whether AI made it: absent keeps the stored answer, and a
		// cleared image takes its answer with it, as on an event.
		for _, field := range []string{"ai_use", "image_ai"} {
			if msg := checkPatchedAIAnswer(db, field, req); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
		}
		if raw, present := req["ai_use"]; present {
			s.AIUse = nil
			if v, _ := raw.(string); v != "" {
				s.AIUse = &v
			}
		}
		if raw, present := req["image_ai"]; present {
			s.ImageAI = nil
			if v, _ := raw.(string); v != "" {
				s.ImageAI = &v
			}
		}
		// Whether it is a paid event, as on an event: absent keeps the template's
		// answer, null or "" takes it back to unsaid, and the dates that
		// still follow the series take whatever the template now says.
		if msg := patchedAdmission(req); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		if raw, present := req["admission"]; present {
			s.Admission = nil
			if v, _ := raw.(string); v != "" {
				s.Admission = &v
			}
		}
		if s.ImageURL == "" {
			s.ImageAI = nil
		}

		// The times. An edit that sends neither keeps both; one that
		// moves the start alone keeps how long each date lasts.
		zone := seriesZone(db, s.NodeID, s.Timezone)
		startsAt := s.StartsAt
		text("starts_at", &startsAt)
		var endsAt *string
		_, endsPresent := req["ends_at"]
		if endsPresent {
			if v, _ := req["ends_at"].(string); strings.TrimSpace(v) != "" {
				endsAt = &v
			}
		}
		// `from` is "this and every later date": the rule as it stands
		// keeps the dates before it, and a new rule takes over from there.
		// A `from` at or before the first date is the whole series, so it
		// is treated as the ordinary edit it amounts to.
		fromKey := ""
		if raw, present := req["from"]; present {
			v, _ := raw.(string)
			v = strings.TrimSpace(v)
			day, err := time.ParseInLocation(time.DateOnly, v, zone)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "from must be a date, like 2027-06-30")
				return
			}
			if v < time.Now().In(zone).Format(time.DateOnly) {
				writeJSONError(w, http.StatusBadRequest, "from cannot be a date that has passed")
				return
			}
			if first, err := clock.Parse(s.StartsAt); err == nil && v > s.OccurrenceKey(first) {
				fromKey = v
				if _, sent := req["starts_at"]; !sent {
					// No new time: the rule's own clock, on that date.
					wall := first.In(zone)
					startsAt = clock.Format(time.Date(day.Year(), day.Month(), day.Day(),
						wall.Hour(), wall.Minute(), wall.Second(), 0, zone))
				}
			}
		}
		start, duration, bad := seriesTimes(startsAt, endsAt, zone)
		if bad == "" && fromKey != "" && start.Format(time.DateOnly) < fromKey {
			bad = "the new first date cannot be before the date the change starts from"
		}
		if bad != "" {
			writeJSONError(w, http.StatusBadRequest, bad)
			return
		}
		if !endsPresent {
			duration = s.Duration
		}

		rule := s.Rule
		if raw, present := req["repeat"]; present {
			b, _ := json.Marshal(raw)
			rule = eventsource.Rule{}
			if err := json.Unmarshal(b, &rule); err != nil {
				writeJSONError(w, http.StatusBadRequest, "repeat must say how the event repeats")
				return
			}
		} else if rule.Freq == "monthly_weekday" {
			// The stored ordinal was derived from the old start. Let the
			// new one say which weekday of the month it is.
			rule.Ordinal = 0
		}
		rule, err := rule.Normalize(start)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		ruleJSON, _ := json.Marshal(rule)
		instanceZone := settings.EffectiveTimezone(db)

		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to update repeating event"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()
		if fromKey != "" {
			splitEventSeries(w, r, db, tx, s, user, fromKey, string(ruleJSON), start, duration)
			return
		}
		if _, err := tx.Exec(
			`UPDATE event_series SET rule = ?, starts_at = ?, duration_seconds = ?, timezone = ?,
			 title = ?, description = ?, location = ?, visibility = ?, image_url = ?, image_alt = ?,
			 event_url = ?, ai_use = ?, image_ai = ?, admission = ?,
			 updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			string(ruleJSON), clock.Format(start), int64(duration/time.Second), nullableZone(s.Timezone),
			s.Title, s.Description, s.Location, s.Visibility, s.ImageURL, s.ImageAlt,
			s.EventURL, s.AIUse, s.ImageAI, s.Admission, s.ID,
		); err != nil {
			http.Error(w, `{"error":"failed to update repeating event"}`, http.StatusInternalServerError)
			return
		}
		updated, err := eventsource.LoadSeries(tx, s.ID, instanceZone)
		if err == nil {
			err = updated.Reconcile(tx, materializeNow())
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			http.Error(w, `{"error":"failed to update repeating event"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEvent(db, user.ID, "event_series.update", "event_series", s.ID, "{}", clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(buildSeriesPayload(db, updated))
	}
}

// splitEventSeries is the `from` half of a series edit. s carries the
// edited fields; the stored series is untouched until here.
//
// The dates from that day on are handed to a new series rather than
// deleted and made again, so an edit that changes the room from March
// keeps March's addresses, exactly as an edit of the whole series does.
// The skip list from that day on goes with them, so a date somebody
// removed stays removed. The old rule is given a last date, the day
// before, and is otherwise left as it was: what it says about the dates
// it keeps has not changed.
func splitEventSeries(w http.ResponseWriter, r *http.Request, db *database.DB, tx *sql.Tx,
	s *eventsource.Series, user *model.User, fromKey, ruleJSON string, start time.Time, duration time.Duration) {
	fail := func() {
		http.Error(w, `{"error":"failed to update repeating event"}`, http.StatusInternalServerError)
	}
	var oldRuleJSON string
	if err := tx.QueryRow(`SELECT rule FROM event_series WHERE id = ?`, s.ID).Scan(&oldRuleJSON); err != nil {
		fail()
		return
	}
	var oldRule eventsource.Rule
	if err := json.Unmarshal([]byte(oldRuleJSON), &oldRule); err != nil {
		fail()
		return
	}
	day, err := time.Parse(time.DateOnly, fromKey)
	if err != nil {
		fail()
		return
	}
	oldRule.Until = day.AddDate(0, 0, -1).Format(time.DateOnly)
	endedJSON, _ := json.Marshal(oldRule)

	newID := auth.NewUUIDv7()
	steps := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO event_series (id, node_id, created_by, rule, starts_at, duration_seconds, timezone,
		   title, description, location, visibility, image_url, image_alt, event_url, ai_use, image_ai, admission)
		  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			[]any{newID, s.NodeID, s.CreatedBy, ruleJSON, clock.Format(start), int64(duration / time.Second),
				nullableZone(s.Timezone), s.Title, s.Description, s.Location, s.Visibility,
				s.ImageURL, s.ImageAlt, s.EventURL, s.AIUse, s.ImageAI, s.Admission}},
		{`UPDATE events SET series_id = ? WHERE series_id = ? AND series_occurrence >= ?`,
			[]any{newID, s.ID, fromKey}},
		{`UPDATE event_series_skips SET series_id = ? WHERE series_id = ? AND occurrence >= ?`,
			[]any{newID, s.ID, fromKey}},
		{`UPDATE event_series SET rule = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			[]any{string(endedJSON), s.ID}},
	}
	for _, step := range steps {
		if _, err := tx.Exec(step.query, step.args...); err != nil {
			fail()
			return
		}
	}
	// The co-hosts go with the later dates, on the same terms and without
	// being asked again (docs/adr/2026-12-22-a-repeating-event-keeps-its-
	// co-hosts.md). Copied before the reconcile, so a date the new rule adds
	// wears them like the dates handed over.
	if err := eventsource.CopySeriesLinks(tx, s.ID, newID); err != nil {
		fail()
		return
	}
	made, err := eventsource.LoadSeries(tx, newID, settings.EffectiveTimezone(db))
	if err == nil {
		err = made.Reconcile(tx, materializeNow())
	}
	var dates int
	if err == nil {
		err = tx.QueryRow(`SELECT COUNT(*) FROM events WHERE series_id = ? AND removed_at IS NULL`, newID).Scan(&dates)
	}
	if err != nil {
		fail()
		return
	}
	if dates == 0 {
		writeJSONError(w, http.StatusBadRequest, "that would put nothing on the calendar in the next 90 days. Check the first and last dates")
		return
	}
	if err := tx.Commit(); err != nil {
		fail()
		return
	}
	auth.LogAuditEventJSON(db, user.ID, "event_series.split", "event_series", newID,
		map[string]any{"from": fromKey, "continues": s.ID}, clientIP(r))
	notifySeriesCoHostsOfChange(db, user.ID, newID, made.Title)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(buildSeriesPayload(db, made))
}

// EndEventSeries handles DELETE /api/v1/event-series/{id}: the event
// stops repeating. The dates that have not started and still follow the
// series come off the calendar; everything that already happened stays,
// as ordinary events, because it happened. So does any date somebody
// edited on its own — it left the series when they did.
func EndEventSeries(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, user, ok := loadEditableSeries(w, r, db)
		if !ok {
			return
		}
		now := time.Now()
		rows, err := db.Query(`SELECT id, starts_at FROM events WHERE series_id = ?`, s.ID)
		if err != nil {
			http.Error(w, `{"error":"failed to end repeating event"}`, http.StatusInternalServerError)
			return
		}
		var upcoming []string
		for rows.Next() {
			var id, startsAt string
			if err := rows.Scan(&id, &startsAt); err != nil {
				_ = rows.Close()
				http.Error(w, `{"error":"failed to end repeating event"}`, http.StatusInternalServerError)
				return
			}
			if t, err := clock.Parse(startsAt); err == nil && t.After(now) {
				upcoming = append(upcoming, id)
			}
		}
		scanErr := rows.Err()
		_ = rows.Close()
		if scanErr != nil {
			http.Error(w, `{"error":"failed to end repeating event"}`, http.StatusInternalServerError)
			return
		}

		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to end repeating event"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()
		for _, id := range upcoming {
			if _, err = tx.Exec(`DELETE FROM events WHERE id = ?`, id); err != nil {
				break
			}
		}
		if err == nil {
			_, err = tx.Exec(`UPDATE events SET series_id = NULL, series_occurrence = '' WHERE series_id = ?`, s.ID)
		}
		if err == nil {
			_, err = tx.Exec(`DELETE FROM event_series WHERE id = ?`, s.ID)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			http.Error(w, `{"error":"failed to end repeating event"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "event_series.end", "event_series", s.ID,
			map[string]any{"removed": len(upcoming)}, clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "removed": len(upcoming)})
	}
}
