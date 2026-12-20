# A repeating event is a rule that makes real events

**Status:** accepted, 2026-12-04. Supersedes the withdrawal of recurrence in
docs/adr/101 for events a patch writes itself. The retired `recurrence`
label stays retired. Applies docs/adr/031, 045, 049, 065, 093 and 115.
Issue #508. Amended by
docs/adr/2026-12-09-a-list-row-may-say-it-repeats.md: a list row now says
how often it repeats (`repeats`), and still carries no `series_id` or
`repeat`.

## Context

docs/adr/101 withdrew "Repeats weekly" because it was a word and nothing
else: one row, one date, a feed with no RRULE. docs/adr/049 says Patchwork
states only what it enforces, so removing the word was right. ADR 101 also
said what would come next if that proved too thin: "expansion is its own
ADR and its own piece of work". This is that record.

The withdrawal left two answers, and both leave out the patches that write
their own calendar:

- **Add each date.** A weekly open mic is 52 events a year, and a change of
  room is 52 edits.
- **Attach the calendar as an event source.** That needs a calendar kept
  somewhere else. A band or a new collective often has none, and "adopt
  another service to post a rehearsal" sits badly beside "runs fully
  self-contained".

The comment that recorded the withdrawal priced expansion as a data model
still to be chosen: real occurrences or a virtual expander, an exception
model, a decision at every list and count about which Tuesday it means.
The feed importer has since made that choice. It expands a rule into real
`events` rows inside a 90-day horizon, remembers which occurrence each row
is, and keeps a skip list so a removed date stays removed (docs/adr/031).
Every list, count, cursor, map and feed already reads those rows.

## Decision

**1. A series is a rule and a template, and its dates are ordinary events.**
`event_series` holds how the event repeats and what every date says. The
hourly pass materializes its occurrences into `events` rows up to the
importer's own horizon (`eventsource.Horizon`, 90 days), each carrying
`series_id` and `series_occurrence`. Nothing is expanded at read time and
no surface learns a new concept: a date of a series is an event. That is
also the answer to docs/adr/049, since what the form says is on the
calendar is on the calendar.

**2. Three shapes, not an RRULE.** Weekly on chosen weekdays, monthly on a
day number, and monthly on the nth or last weekday, each with an interval
and an optional last date. The API field is `repeat`, an object; a client
never sends an RRULE string. `recurrence` is still refused, and its message
now names `repeat`.

**3. The first date is one of the rule's own dates.** A rule its start does
not fit is a 400. Otherwise every surface would have to decide whether a
Tuesday belongs to a Thursday series. Monthly on the 29th to 31st falls on
the last day of a shorter month, because "no meeting in February" is not
what anyone means by monthly.

**4. A rule that would put nothing on the calendar is refused.** A series
with no dates inside the horizon is a promise with nothing behind it, so
creating one is a 400 and nothing is stored.

**5. The rule repeats on the patch's clock.** The series stores its first
start as an instant, like an event, and its zone as NULL-means-inherit
(docs/adr/045). Occurrences are produced on that wall clock in the resolved
zone, so 7pm stays 7pm across a daylight-saving change (docs/adr/065).

A time of day the clocks skip (2:30am on the night they go forward) is read
with the offset from before the change, as iCalendar reads it, so that one
date is at 3:30. A time the clocks repeat takes the first. Each still gets
exactly one event.

A date still following its series has no time of its own, so the hourly
pass moves one that has not started and is not where the rule puts it. That
is what keeps the calendar right when a zone's own rules change.

A patch that changes zone and keeps the clock moves the series with its
dates. One that keeps the instants pins the series, and the dates still
following it, to the zone the rule was written in. "Tuesdays at 7pm" names
a weekday and an hour and both are the old zone's: read from far enough
away the same instants fall on Wednesday, so a rule left to inherit the new
zone would stop describing its own dates and the next pass would add a
second set beside them.

**6. An occurrence is keyed by its local date.** A rule produces at most
one date a day, so the date identifies it. Moving a series from 7pm to 8pm
therefore rewrites its rows in place, and their addresses and calendar UIDs
(both derived from the event id) survive. Keyed by instant, the same edit
would delete and re-create every date.

**7. Editing or deleting one date takes it out of the series.** Either act
goes through the ordinary event routes, records the date in
`event_series_skips`, and for an edit clears the row's `series_id`. The
date is then an ordinary event. This is the whole exception model: the week
the rehearsal moves is an event somebody edited.

**8. Editing the series reaches only what still follows it and has not
started.** A date somebody edited on its own left the series when they did,
so a series edit never overwrites a hand-made change. A date that already
happened is the record. Dates the new rule no longer means are deleted;
missing ones are added.

**8a. A change can start from one date.** A series edit carrying `from`
changes that date and the later ones and leaves the earlier ones as they
were. The rule as it stood is given a last date, the day before, and a new
rule takes over. The dates from that day on are handed to the new rule and
rewritten in place, with their part of the skip list, so their addresses
survive exactly as they do in an edit of the whole series. A `from` at or
before the first date is the whole series and is treated as that.

**9. Ending a series removes the dates that have not started and keeps the
rest** as ordinary events. Nothing is left for the hourly pass to revive.

**10. A series is made by people who hold a role on the patch.** A member
or admin of an active patch; on an unclaimed patch, a trusted contributor
the grant reaches, or an instance admin. Three consequences:

- A suggestion is one date. A series is standing machinery, and a reviewer
  approving one listing would be approving every date the rule ever makes.
- The rule is changed or ended by whoever could edit every one of its
  dates: an admin of the patch, or the member who made it.
- An instance admin holding no role on a patch that has admins of its own
  cannot make, read, change or end a series there (docs/adr/115). This is
  built as ADR 115's end state rather than added to the list of reaches
  issue #286 has to remove. Such a caller gets a 404 from the series
  routes, which have no public address to be refused entry to.

**11. Quiet.** The first date is delivered to ActivityPub followers the way
a single event is. Materializing the rest notifies nobody (docs/adr/093)
and federates nothing, like the CSV door.

**12. Feeds need nothing.** Each date is its own VEVENT, which is what an
imported series already is. One VEVENT with an RRULE was considered and
dropped: it would need the exception dates expressed too, and a date edited
on its own would have to be emitted as an override of a series it no longer
belongs to.

**13. The series travels in a seamrip.** The dates past the horizon exist
nowhere but in the rule, so a fork without it would keep ninety days of a
weekly rehearsal and then stop having one, which is the `seats` mistake
again. The skip list travels with it. In a member seamrip a series travels
only on a patch the viewer administers; elsewhere its dates arrive as
ordinary events.

## For client developers

- `POST /api/v1/events` accepts `repeat`: `{"freq": "weekly" |
  "monthly_date" | "monthly_weekday", "interval", "weekdays", "ordinal",
  "until"}`. The response is the first date. 403 where the caller could
  only suggest.
- `GET /api/v1/events/{id}` adds `series_id` and `repeat` on a date of a
  series. Lists do not carry either.
- `PATCH` and `DELETE /api/v1/events/{id}` on such a date detach or skip
  it, as above. A client that edits a date should say so first.
- `GET | PATCH | DELETE /api/v1/event-series/{id}` read, change and end the
  rule. `PATCH` keeps what it is not sent.
- `PATCH` with `from` (a local date, `YYYY-MM-DD`) changes that date and
  the later ones only. The response is then a **new** series with a new
  id; the dates before `from` stay on the old one. `starts_at`, if sent,
  is the new first date and cannot be earlier than `from`.

## Consequences

- A series with no last date holds about 13 weekly rows at a time, and at
  most 200 (`MaxSeriesOccurrences`).
- A date more than 90 days out is not on the calendar yet. The form says
  so. The events list cannot show next summer's rehearsal.
- Changing the rule's weekday deletes the upcoming dates on the old day,
  and with them any event links those dates held.
- An existing single event cannot be turned into a series; the repeat
  control is offered at creation only.
- Old rows still carrying a `recurrence` word are untouched and keep their
  caveat on the event page.
- After a zone change that keeps the instants, a repeating event shows the
  zone it was written in while the patch's other events read in the new
  one. Editing every date and picking a time in the new zone moves it over.
- Calendar subscribers get one entry per date, not one repeating entry, and
  nothing past the horizon (decision 12).
