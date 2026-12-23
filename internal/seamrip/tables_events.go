package seamrip

// eventTables is the part of Tables that carries the calendars: sources, series, events and their links.
func eventTables() []Table {
	return []Table{
		{
			File: "aggregators.json",
			Name: "aggregators",
			// Ahead of event_sources: a crosswalk entry references its
			// aggregator, and Import retries only within a table.
			//
			// paused is exported as 1, not as it stands: a fork inherits
			// the crosswalk's labour but not the decision to let an
			// outside feed write onto its patches (docs/adr/056). The new
			// steward attaches it themselves, or it never fetches.
			Query: `SELECT id, name, type, url, added_by, 1 AS paused,
				created_at, updated_at FROM aggregators`,
			Columns: cols(id("id"), c("name"), c("type"), c("url"),
				id("added_by"), c("paused"), c("created_at"), c("updated_at")),
		},
		{
			File: "event_sources.json",
			Name: "event_sources",
			// Feed URLs (a Google Calendar secret address is one) are
			// quasi-secrets; the admin seamrip is already a custody
			// transfer (docs/adr/012), so they travel. Fetch state stays
			// behind — the fork re-syncs from scratch.
			Query: `SELECT id, node_id, type, url, added_by, aggregator_id, name_key,
				suggests, local_time_stamped_utc, visibility, created_at, updated_at FROM event_sources`,
			// aggregator_id + name_key make a row a crosswalk entry
			// (docs/adr/056). They travel because the crosswalk is dozens
			// of names mapped by hand — community labour, and the reason
			// seamrip exists. What does not travel is the standing to act
			// on them: the aggregator arrives paused.
			//
			// suggests travels with them and must: losing it would turn
			// every suggesting entry into a publishing one, and the fork
			// would publish onto patches that only ever agreed to be
			// asked.
			//
			// local_time_stamped_utc travels for the same shape of reason
			// (docs/adr/073). It is a finding about the publisher, not
			// about this instance — somebody read the feed's markup
			// against the page and established that it stamps local time
			// as UTC, and that stays true after a fork. Losing it would
			// have the fork re-import the same events hours off, with no
			// trace of the reason they were ever right here.
			//
			// visibility is the feed's default tier
			// (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-
			// the-patch-allows.md). It travels beside the events it
			// stamped, so the fork's next sync keeps putting new rows
			// where the patch put the old ones. Defaulted to public for an
			// archive written before the column existed.
			Columns: cols(id("id"), id("node_id"), c("type"), c("url"),
				id("added_by"), id("aggregator_id"), c("name_key"),
				def("suggests", 0), def("local_time_stamped_utc", 0),
				def("visibility", "public"),
				c("created_at"), c("updated_at")),
		},
		{
			File: "aggregator_ignored_names.json",
			Name: "aggregator_ignored_names",
			// Judging that "PA" names no organization is the same act of
			// curation as judging that "Binns Park" does, so it travels
			// with the crosswalk (docs/adr/056). A fork that lost it
			// would re-derive the same list by hand.
			Query: `SELECT aggregator_id, name_key, ignored_by, created_at
				FROM aggregator_ignored_names`,
			Columns: cols(id("aggregator_id"), c("name_key"), id("ignored_by"),
				c("created_at")),
		},
		{
			File: "aggregator_programs.json",
			Name: "aggregator_programs",
			// Recognizing that a venue's listed tour is the historical
			// society's is knowledge the feed does not contain and a
			// machine cannot re-derive — the organization is named nowhere
			// in it (docs/adr/063). Losing this on a fork would mean
			// recognizing every program again from memory, which is the
			// same loss as losing the crosswalk and travels for the same
			// reason.
			//
			// backfilled_at stays behind, so the fork's first pass is
			// silent back-fill rather than a notification per offer. That
			// is docs/adr/056's rule read through a restore: nobody wants
			// the fork's opening act to be forty announcements.
			Query: `SELECT id, aggregator_id, name_key, title_key, display_title,
				node_id, credited_by, created_at FROM aggregator_programs`,
			Columns: cols(id("id"), id("aggregator_id"), c("name_key"),
				c("title_key"), c("display_title"), id("node_id"),
				id("credited_by"), c("created_at")),
		},
		{
			File: "event_source_skips.json",
			Name: "event_source_skips",
			Query: `SELECT source_id, uid, occurrence, created_at
				FROM event_source_skips`,
			Columns: cols(id("source_id"), c("uid"), c("occurrence"),
				c("created_at")),
		},
		{
			// A repeating event's rule (docs/adr/2026-12-04-a-repeating-
			// event-is-a-rule-that-makes-real-events.md). Ahead of events,
			// which point at it. It travels for the reason seats do: the
			// dates past the horizon exist nowhere but in this row, so a
			// fork that left it behind would keep ninety days of a weekly
			// rehearsal and then quietly stop having one.
			File: "event_series.json",
			Name: "event_series",
			Query: `SELECT id, node_id, created_by, rule, starts_at, duration_seconds,
				timezone, title, description, location, visibility, image_url, image_alt,
				event_url, ai_use, image_ai, admission, created_at, updated_at FROM event_series`,
			Columns: cols(id("id"), id("node_id"), id("created_by"), c("rule"),
				c("starts_at"), c("duration_seconds"), c("timezone"), c("title"),
				c("description"), c("location"), c("visibility"), c("image_url"),
				c("image_alt"), c("event_url"), c("ai_use"), c("image_ai"),
				// Whether its dates are paid ones, as on events below. An archive
				// written before the column existed imports as unsaid.
				def("admission", nil),
				c("created_at"), c("updated_at")),
		},
		{
			// The dates a series must not put back. Without it the fork's
			// first hourly pass would re-create every date somebody
			// deleted, and a second copy of every date somebody edited.
			File:    "event_series_skips.json",
			Name:    "event_series_skips",
			Query:   `SELECT series_id, occurrence, created_at FROM event_series_skips`,
			Columns: cols(id("series_id"), c("occurrence"), c("created_at")),
		},
		{
			// A repeating event's co-hosts (docs/adr/2026-12-22-a-repeating-
			// event-keeps-its-co-hosts.md). It travels for the reason the
			// series does: the dates already made carry their own event
			// links, but the dates past the horizon get their co-hosts from
			// this row, so a fork without it would co-host for ninety days
			// and then stop. Only confirmed ones, as with event links.
			File: "event_series_links.json",
			Name: "event_series_links",
			Query: `SELECT id, series_id, node_id, status, requested_by, can_edit,
				created_at, confirmed_at FROM event_series_links WHERE status = 'confirmed'`,
			Columns: cols(id("id"), id("series_id"), id("node_id"), c("status"),
				id("requested_by"), c("can_edit"), c("created_at"), c("confirmed_at")),
		},
		{
			File: "events.json",
			Name: "events",
			Query: `SELECT id, node_id, created_by, title, description, location,
				latitude, longitude, starts_at, ends_at, timezone, recurrence, visibility,
				image_url, image_alt, event_url, ai_use, image_ai, admission, cancelled_at,
				source_id, source_uid, source_occurrence,
				series_id, series_occurrence,
				created_at, updated_at FROM events
				WHERE removed_at IS NULL AND status = 'active'`,
			Columns: cols(id("id"), id("node_id"), id("created_by"), c("title"),
				c("description"), c("location"), c("latitude"), c("longitude"),
				// starts_at is the instant; timezone is the wall clock it
				// encodes (docs/adr/045). Both travel, or the fork keeps
				// the encoding and loses the fact. Usually NULL, meaning
				// the event inherits its patch's zone — which travels too.
				c("starts_at"), c("ends_at"), c("timezone"), c("recurrence"), c("visibility"),
				def("image_url", ""), def("image_alt", ""),
				// The event's own page out on the web (docs/adr/079). Someone
				// else's URL, like the flyer above — the fork keeps pointing
				// at the venue's listing, which is still the venue's.
				def("event_url", ""),
				// The author's AI answers travel with the event, as with a
				// patch's above.
				def("ai_use", nil), def("image_ai", nil),
				// Whether the event is a paid one, as a person stated it
				// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
				// A fact about the event, so it travels with the row; an
				// archive written before the column imports as unsaid.
				def("admission", nil),
				// The cancelled mark, a fact about the event like the one
				// above; an archive written before the column imports as on.
				def("cancelled_at", nil),
				id("source_id"), c("source_uid"), def("source_occurrence", ""),
				// Which series a date follows, and which of its dates it is.
				// Both or neither: the pair is what stops the fork's first
				// pass from adding a second row for a date it already has.
				id("series_id"), def("series_occurrence", ""),
				c("created_at"), c("updated_at")),
		},
		{
			// An event's other patches (docs/adr/032). A link is a mutual
			// association two sets of admins each consented to — community
			// data by the same argument memberships are, and both ends already
			// travel. Only confirmed links: a pending one is invisible
			// everywhere, and a fork cannot carry a handshake nobody finished.
			// Edit rights travel with the row they were granted on
			// (docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-
			// share-the-pen.md): who may edit a shared event is part of the
			// arrangement both patches made.
			File: "event_links.json",
			Name: "event_links",
			Query: `SELECT id, event_id, node_id, status, initiated_by, requested_by,
				absorb_event_id, can_edit, created_at, confirmed_at
				FROM event_links WHERE status = 'confirmed'`,
			Columns: cols(id("id"), id("event_id"), id("node_id"), c("status"),
				c("initiated_by"), id("requested_by"), id("absorb_event_id"),
				c("can_edit"), c("created_at"), c("confirmed_at")),
		},
		{
			// Offers a credited patch declined (docs/adr/063). After events,
			// because a dismissal points at one and Import retries only
			// within a table. A refusal is that patch's own judgement, and a
			// fork that dropped it would re-offer every declined event on its
			// first sync and owe the same refusal again.
			File: "aggregator_offer_dismissals.json",
			Name: "aggregator_offer_dismissals",
			// Only dismissals whose event survived the export cut — events
			// travel active-only, and a dismissal pointing at a dropped
			// event would arrive orphaned.
			Query: `SELECT d.program_id, d.event_id, d.dismissed_by, d.created_at
				FROM aggregator_offer_dismissals d
				JOIN events e ON e.id = d.event_id
				WHERE e.removed_at IS NULL AND e.status = 'active'`,
			Columns: cols(id("program_id"), id("event_id"), id("dismissed_by"),
				c("created_at")),
		},
		{
			// Doorways to patches on other quilts (docs/adr/032). Stored as
			// host and slug rather than ids, so they survive a fork pointing at
			// the same remote patches they always did.
			File: "event_mentions.json",
			Name: "event_mentions",
			Query: `SELECT id, event_id, host, slug, name, created_at
				FROM event_mentions`,
			Columns: cols(id("id"), id("event_id"), c("host"), c("slug"),
				c("name"), c("created_at")),
		},
	}
}
