package eventsource

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/teambition/rrule-go"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// A repeating event, for a patch that writes its own calendar
// (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
//
// It lives beside the feed importer because it is the same machinery with
// a local rule where the importer has a fetched one: a rule is expanded
// into ordinary `events` rows inside Horizon, each row remembers which
// occurrence it is, and a skip list keeps a removed date from coming
// back. Nothing downstream learns a new concept — a materialized
// occurrence is an event.

// MaxSeriesOccurrences caps how many rows one series may hold inside the
// horizon. A daily rule over 90 days is 90; this is a ceiling on a
// mistake, not a limit anybody should meet.
const MaxSeriesOccurrences = 200

// seriesDateLayout is the occurrence key: the local calendar date. A rule
// produces at most one occurrence a day, and keying by date rather than
// by instant means moving a series from 7pm to 8pm rewrites its rows
// instead of deleting and recreating them — so their addresses, and the
// UIDs a subscribed calendar already holds, survive the edit.
const seriesDateLayout = "2006-01-02"

// Rule is how a series repeats. It is deliberately not an RRULE: three
// shapes cover a rehearsal, an open mic and a monthly meeting, and a form
// that offers those three can be read by the person filling it in.
type Rule struct {
	// Freq is "weekly", "monthly_date" (the same day number each month)
	// or "monthly_weekday" (the second Tuesday).
	Freq string `json:"freq"`
	// Interval is every N weeks or months. 0 reads as 1.
	Interval int `json:"interval,omitempty"`
	// Weekdays, for weekly: "mo".."su". Empty means the weekday the
	// series starts on.
	Weekdays []string `json:"weekdays,omitempty"`
	// Ordinal, for monthly_weekday: 1..4, or -1 for the last. 0 means
	// whichever the start date is.
	Ordinal int `json:"ordinal,omitempty"`
	// MonthDay, for monthly_date: the day number the series was started
	// on. Always derived from the start, never taken from a client; it is
	// here so a reader of one occurrence can say "the 31st" on the page
	// for a February date that fell on the 28th.
	MonthDay int `json:"month_day,omitempty"`
	// Until is the last local date an occurrence may fall on, inclusive.
	// Empty means the series runs until somebody ends it.
	Until string `json:"until,omitempty"`
}

var seriesWeekdays = map[string]rrule.Weekday{
	"mo": rrule.MO, "tu": rrule.TU, "we": rrule.WE, "th": rrule.TH,
	"fr": rrule.FR, "sa": rrule.SA, "su": rrule.SU,
}

var seriesWeekdayOf = map[time.Weekday]string{
	time.Monday: "mo", time.Tuesday: "tu", time.Wednesday: "we", time.Thursday: "th",
	time.Friday: "fr", time.Saturday: "sa", time.Sunday: "su",
}

var seriesWeekdayOrder = []string{"mo", "tu", "we", "th", "fr", "sa", "su"}

// Normalize validates a rule against the series' first start, read in the
// series' zone, and fills in what the start implies. The returned rule is
// the one to store.
//
// The start has to be an occurrence of its own rule. A series that starts
// on a Tuesday and repeats on Thursdays has a first date that is not part
// of it, and every surface would then have to decide whether that Tuesday
// counts.
func (r Rule) Normalize(start time.Time) (Rule, error) {
	out := Rule{Freq: strings.TrimSpace(r.Freq), Interval: r.Interval, Until: strings.TrimSpace(r.Until)}
	if out.Interval == 0 {
		out.Interval = 1
	}
	startDay := seriesWeekdayOf[start.Weekday()]

	switch out.Freq {
	case "weekly":
		if out.Interval < 1 || out.Interval > 4 {
			return out, errors.New("a weekly event repeats every 1 to 4 weeks")
		}
		seen := map[string]bool{}
		for _, d := range r.Weekdays {
			d = strings.ToLower(strings.TrimSpace(d))
			if _, ok := seriesWeekdays[d]; !ok {
				return out, errors.New("weekdays are mo, tu, we, th, fr, sa and su")
			}
			seen[d] = true
		}
		if len(seen) == 0 {
			seen[startDay] = true
		}
		if !seen[startDay] {
			return out, errors.New("the first date has to fall on one of the days the event repeats on")
		}
		for _, d := range seriesWeekdayOrder {
			if seen[d] {
				out.Weekdays = append(out.Weekdays, d)
			}
		}
	case "monthly_date":
		if out.Interval < 1 || out.Interval > 12 {
			return out, errors.New("a monthly event repeats every 1 to 12 months")
		}
		out.MonthDay = start.Day()
	case "monthly_weekday":
		if out.Interval < 1 || out.Interval > 12 {
			return out, errors.New("a monthly event repeats every 1 to 12 months")
		}
		nth := (start.Day()-1)/7 + 1
		isLast := start.AddDate(0, 0, 7).Month() != start.Month()
		switch {
		case r.Ordinal == 0 && nth == 5:
			out.Ordinal = -1
		case r.Ordinal == 0:
			out.Ordinal = nth
		case r.Ordinal == -1 && isLast:
			out.Ordinal = -1
		case r.Ordinal >= 1 && r.Ordinal <= 4 && r.Ordinal == nth:
			out.Ordinal = nth
		default:
			return out, errors.New("the first date has to be the weekday of the month the event repeats on")
		}
	default:
		return out, errors.New("repeat.freq must be weekly, monthly_date or monthly_weekday")
	}

	if out.Until != "" {
		until, err := time.ParseInLocation(seriesDateLayout, out.Until, start.Location())
		if err != nil {
			return out, errors.New("repeat.until must be a date, like 2027-06-30")
		}
		if until.Before(time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())) {
			return out, errors.New("the last date cannot be before the first")
		}
	}
	return out, nil
}

// SeriesOccurrence is one date a rule produces.
type SeriesOccurrence struct {
	Key   string    // local date, YYYY-MM-DD
	Start time.Time // in the series' zone
}

// Expand lists a normalized rule's occurrences in [from, to]. start
// carries the zone: the rule repeats on that wall clock, so a weekly 7pm
// stays 7pm across a daylight-saving change (docs/adr/065).
func (r Rule) Expand(start, from, to time.Time) ([]SeriesOccurrence, error) {
	loc := start.Location()
	opt := rrule.ROption{Dtstart: start, Interval: r.Interval}
	if opt.Interval < 1 {
		opt.Interval = 1
	}
	switch r.Freq {
	case "weekly":
		opt.Freq = rrule.WEEKLY
		for _, d := range r.Weekdays {
			opt.Byweekday = append(opt.Byweekday, seriesWeekdays[d])
		}
	case "monthly_date":
		opt.Freq = rrule.MONTHLY
		day := start.Day()
		if day <= 28 {
			opt.Bymonthday = []int{day}
		} else {
			// The 31st in a 30-day month is its last day, rather than a
			// month with no meeting: offer every day from the 28th up to
			// the one asked for and take the latest the month has.
			for d := 28; d <= day; d++ {
				opt.Bymonthday = append(opt.Bymonthday, d)
			}
			opt.Bysetpos = []int{-1}
		}
	case "monthly_weekday":
		opt.Freq = rrule.MONTHLY
		day := seriesWeekdays[seriesWeekdayOf[start.Weekday()]]
		opt.Byweekday = []rrule.Weekday{day.Nth(r.Ordinal)}
	default:
		return nil, fmt.Errorf("unknown freq %q", r.Freq)
	}
	if r.Until != "" {
		if u, err := time.ParseInLocation(seriesDateLayout, r.Until, loc); err == nil {
			opt.Until = time.Date(u.Year(), u.Month(), u.Day(), 23, 59, 59, 0, loc)
		}
	}
	rule, err := rrule.NewRRule(opt)
	if err != nil {
		return nil, err
	}
	var out []SeriesOccurrence
	for _, t := range rule.Between(from, to, true) {
		t = onWallClock(t.In(loc), start)
		out = append(out, SeriesOccurrence{Key: t.Format(seriesDateLayout), Start: t})
		if len(out) >= MaxSeriesOccurrences {
			break
		}
	}
	return out, nil
}

// onWallClock puts an occurrence's date at the series' own time of day.
// It differs from what it is handed on one night a year: the one whose
// clocks go forward, when a 2:30am does not exist. iCalendar's answer
// (RFC 5545 3.3.5) is to read the missing time with the offset from
// before the change, which lands it at 3:30, an hour late on the clock
// and exactly on time by the count of hours since last week. Left to the
// zone database alone it came out at 1:30, an hour before anyone is due.
//
// The night the clocks go back has the time twice, and takes the first.
func onWallClock(t, start time.Time) time.Time {
	loc := start.Location()
	h, m, sec := start.Clock()
	want := time.Date(t.Year(), t.Month(), t.Day(), h, m, sec, 0, loc)
	if wh, wm, _ := want.Clock(); wh == h && wm == m {
		return want
	}
	_, before := want.Add(-3 * time.Hour).Zone()
	return time.Date(t.Year(), t.Month(), t.Day(), h, m, sec, 0, time.UTC).
		Add(-time.Duration(before) * time.Second).In(loc)
}

// Series is one event_series row with its zone resolved.
type Series struct {
	ID          string
	NodeID      string
	CreatedBy   string
	Rule        Rule
	StartsAt    string
	Duration    time.Duration
	Timezone    string // the series' own; "" inherits
	Zone        *time.Location
	Title       string
	Description string
	Location    string
	Visibility  string
	ImageURL    string
	ImageAlt    string
	EventURL    string
	AIUse       *string
	ImageAI     *string
	// Admission is the template's answer to "is it a paid event": "paid",
	// or nil for unsaid. Every date the rule makes carries it
	// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
	Admission *string
}

// querier is the part of *sql.DB and *sql.Tx this file reads through, so
// creating a series and materializing it can share one transaction.
type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// LoadSeries reads a series and resolves its zone the way an event's is
// resolved: its own, else its patch's, else the instance's
// (docs/adr/045). instanceZone is passed in because the instance's zone
// is a setting, and a transaction should not go looking for it.
func LoadSeries(q querier, id, instanceZone string) (*Series, error) {
	var s Series
	var ruleJSON, zoneName string
	var seconds int64
	var tz *string
	err := q.QueryRow(
		`SELECT s.id, s.node_id, s.created_by, s.rule, s.starts_at, s.duration_seconds,
		        s.timezone, COALESCE(NULLIF(s.timezone,''), NULLIF(n.timezone,''), ?),
		        s.title, s.description, s.location, s.visibility,
		        s.image_url, s.image_alt, s.event_url, s.ai_use, s.image_ai, s.admission
		 FROM event_series s JOIN nodes n ON n.id = s.node_id WHERE s.id = ?`,
		instanceZone, id,
	).Scan(&s.ID, &s.NodeID, &s.CreatedBy, &ruleJSON, &s.StartsAt, &seconds,
		&tz, &zoneName, &s.Title, &s.Description, &s.Location, &s.Visibility,
		&s.ImageURL, &s.ImageAlt, &s.EventURL, &s.AIUse, &s.ImageAI, &s.Admission)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(ruleJSON), &s.Rule); err != nil {
		return nil, fmt.Errorf("series %s rule: %w", id, err)
	}
	if tz != nil {
		s.Timezone = strings.TrimSpace(*tz)
	}
	s.Duration = time.Duration(seconds) * time.Second
	s.Zone = loadZone(zoneName)
	return &s, nil
}

// desired is what the rule wants on the calendar right now: occurrences
// from a day ago (so tonight's show is not dropped mid-show) to the
// horizon, less the dates on the skip list.
func (s *Series) desired(q querier, now time.Time) ([]SeriesOccurrence, error) {
	first, err := clock.Parse(s.StartsAt)
	if err != nil {
		return nil, fmt.Errorf("series %s starts_at: %w", s.ID, err)
	}
	first = first.In(s.Zone)
	from := now.Add(-pastGrace)
	if first.After(from) {
		from = first
	}
	occs, err := s.Rule.Expand(first, from, now.Add(Horizon))
	if err != nil {
		return nil, err
	}
	// A skip list read in part is worse than one not read at all: every
	// date missing from it is a date somebody removed that the rule would
	// put back. So a failed read stops the pass.
	keys, err := stringColumn(q, `SELECT occurrence FROM event_series_skips WHERE series_id = ?`, s.ID)
	if err != nil {
		return nil, fmt.Errorf("series %s skips: %w", s.ID, err)
	}
	skipped := map[string]bool{}
	for _, k := range keys {
		skipped[k] = true
	}
	out := occs[:0]
	for _, o := range occs {
		if !skipped[o.Key] {
			out = append(out, o)
		}
	}
	return out, nil
}

func (s *Series) times(o SeriesOccurrence) (string, any) {
	starts := clock.Format(o.Start)
	if s.Duration <= 0 {
		return starts, nil
	}
	return starts, clock.Format(o.Start.Add(s.Duration))
}

// stringColumn reads a one-column result whole, or not at all.
func stringColumn(q querier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Materialize inserts the occurrences the rule wants and the calendar
// does not have yet, and returns how many it added. It never removes a
// row, and one a moderator removed is never put back.
//
// The one thing it changes on a row that exists is the instant of a date
// that has not started and no longer sits where the rule puts it. A date
// still following its series has no time of its own, only the rule's wall
// clock, so when the zone's own rules move (a government changes when its
// clocks change) the stored instant is what is wrong. Nothing else on the
// row is touched here; that is Reconcile's, after an edit.
//
// Silent by design, like the CSV door: no notification (docs/adr/093) and
// no ActivityPub delivery per occurrence. The first date is announced by
// whoever created the series; the hourly top-up is not news.
func (s *Series) Materialize(q querier, now time.Time) (int, error) {
	want, err := s.desired(q, now)
	if err != nil {
		return 0, err
	}
	type held struct {
		id, startsAt string
		removed      bool
	}
	have := map[string]held{}
	rows, err := q.Query(
		`SELECT id, series_occurrence, starts_at, removed_at IS NOT NULL FROM events WHERE series_id = ?`, s.ID)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var h held
		var k string
		if err := rows.Scan(&h.id, &k, &h.startsAt, &h.removed); err != nil {
			_ = rows.Close()
			return 0, err
		}
		have[k] = h
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()

	added := 0
	for _, o := range want {
		if h, ok := have[o.Key]; ok {
			at, err := clock.Parse(h.startsAt)
			if h.removed || err != nil || !at.After(now) || at.Equal(o.Start) {
				continue
			}
			starts, ends := s.times(o)
			if _, err := q.Exec(`UPDATE events SET starts_at = ?, ends_at = ? WHERE id = ?`, starts, ends, h.id); err != nil {
				return added, fmt.Errorf("move occurrence %s: %w", o.Key, err)
			}
			continue
		}
		id := auth.NewUUIDv7()
		starts, ends := s.times(o)
		var tz any
		if s.Timezone != "" {
			tz = s.Timezone
		}
		res, err := q.Exec(
			`INSERT OR IGNORE INTO events (id, node_id, created_by, title, description, location,
			 starts_at, ends_at, timezone, recurrence, visibility, image_url, image_alt, event_url,
			 status, ap_id, ai_use, image_ai, admission, series_id, series_occurrence)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?, ?)`,
			id, s.NodeID, s.CreatedBy, s.Title, s.Description, s.Location,
			starts, ends, tz, s.Visibility, s.ImageURL, s.ImageAlt, s.EventURL,
			ap.EventAPID(ap.GetDomain(), id), s.AIUse, s.ImageAI, s.Admission, s.ID, o.Key,
		)
		if err != nil {
			return added, fmt.Errorf("insert occurrence %s: %w", o.Key, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
			if err := wearSeriesLinks(q, s.ID, id); err != nil {
				return added, fmt.Errorf("co-hosts of occurrence %s: %w", o.Key, err)
			}
		}
	}
	return added, nil
}

// Reconcile brings the upcoming occurrences in line with a series that
// was just edited: those the rule still wants take the series' fields and
// times, those it no longer wants are deleted, and the missing ones are
// added.
//
// It reaches only rows that still follow the series and have not started.
// A date somebody edited on its own was detached when they did it, so no
// hand-made change is ever overwritten here; and a date that has already
// happened is the record, which an edit to the rule does not rewrite.
func (s *Series) Reconcile(q querier, now time.Time) error {
	want, err := s.desired(q, now)
	if err != nil {
		return err
	}
	byKey := map[string]SeriesOccurrence{}
	for _, o := range want {
		byKey[o.Key] = o
	}

	type row struct{ id, key, startsAt string }
	var upcoming []row
	rows, err := q.Query(
		`SELECT id, series_occurrence, starts_at FROM events
		 WHERE series_id = ? AND removed_at IS NULL`, s.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.key, &r.startsAt); err != nil {
			_ = rows.Close()
			return err
		}
		if t, err := clock.Parse(r.startsAt); err != nil || !t.After(now) {
			continue
		}
		upcoming = append(upcoming, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	for _, r := range upcoming {
		o, ok := byKey[r.key]
		if !ok {
			if _, err := q.Exec(`DELETE FROM events WHERE id = ?`, r.id); err != nil {
				return err
			}
			continue
		}
		starts, ends := s.times(o)
		var tz any
		if s.Timezone != "" {
			tz = s.Timezone
		}
		if _, err := q.Exec(
			`UPDATE events SET title = ?, description = ?, location = ?, starts_at = ?, ends_at = ?,
			 timezone = ?, visibility = ?, image_url = ?, image_alt = ?, event_url = ?,
			 ai_use = ?, image_ai = ?, admission = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			 WHERE id = ?`,
			s.Title, s.Description, s.Location, starts, ends, tz, s.Visibility,
			s.ImageURL, s.ImageAlt, s.EventURL, s.AIUse, s.ImageAI, s.Admission, r.id,
		); err != nil {
			return err
		}
	}
	_, err = s.Materialize(q, now)
	return err
}

// OccurrenceKey is the skip-list key for an instant in this series: the
// local date it falls on.
func (s *Series) OccurrenceKey(t time.Time) string {
	return t.In(s.Zone).Format(seriesDateLayout)
}

// MaterializeAllSeries is the hourly top-up: every series on a live patch
// gets the occurrences that have come inside the horizon since the last
// pass. A series on an archived or removed patch lies dormant, as a feed
// does, and resumes when the patch does.
func MaterializeAllSeries(db *database.DB, now time.Time) {
	ids, err := stringColumn(db,
		`SELECT s.id FROM event_series s
		 JOIN nodes n ON n.id = s.node_id
			AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL`)
	if err != nil {
		log.Printf("eventsource: list series: %v", err)
		return
	}

	zone := settings.EffectiveTimezone(db)
	for _, id := range ids {
		s, err := LoadSeries(db, id, zone)
		if err != nil {
			log.Printf("eventsource: load series %s: %v", id, err)
			continue
		}
		if _, err := s.Materialize(db, now); err != nil {
			log.Printf("eventsource: materialize series %s: %v", id, err)
		}
	}
}
