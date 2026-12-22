# A repeating event keeps its co-hosts

Status: accepted, 2026-12-22.

Amends
`docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md`
and
`docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md`.
The handshake is still docs/adr/032's.

## Context

A co-host link is made to one event, and each date of a repeating event is
its own event. So a co-host named on a weekly night was on one date. The
event form hid the co-hosts field for a repeating event, on the reasoning
that "a co-host is added on the date it is for", and nothing on screen said
so. The maintainer added a co-host to a repeating event and found one date
on the co-host's page.

Three things followed from links living only on dates. The dates the hourly
pass adds started with no co-hosts. Changing the rule's weekday deleted the
upcoming dates and their links with them, which the repeating-events record
lists as a consequence. And a venue and the person who runs its open mic had
to be linked again every week.

## Decision

**A series holds its own co-hosts, and its dates wear them.**
`event_series_links` is one row per patch co-hosting a series. A confirmed
row is copied onto each upcoming date as an ordinary `event_links` row, and
onto each new date when the series makes it. Every list, feed, page and
count keeps reading `event_links` and none of them knows a series link
exists. `internal/eventsource/series_links.go` is the only place a series
link is put on a date or taken off one.

1. **One yes covers the dates not made yet.** The owner's side asks once
   and the co-host's admins confirm once. They agreed to the repeating
   event. Asking again each time a date comes inside the horizon would be a
   bell every week for something already agreed, and stepping off is one
   request.
2. **Co-hosts carry over when the later dates change.** A series changed
   "from this date" becomes a new series, and the arrangement is copied to
   it on the same terms, pending requests included. Each confirmed
   co-host's admins are told once (`event.series_link_changed`), which is
   how they learn there is something to step off.
3. **Edit rights are over single dates.** `can_edit` on a series link is
   carried to every upcoming date, where it means what it means on any
   event. Nothing a co-host holds reaches the rule or the template, which
   stay with `seriesEditable`.
4. **Only the owner's side asks for a whole series.** A patch that wants
   onto somebody else's repeating event still asks per date. The table has
   no `initiated_by`.
5. **Nothing is spread backwards.** A co-host already on one date of a
   series stays on that date. Putting them on the rest takes a request on
   the series and a yes, like any other.
6. **The co-host's page lists every date**, as the owner's does. Collapsing
   a repeating event to one row is a separate question about both pages.

**The reach is Reconcile's.** A series link is put on, changed on, and
taken off only the dates that still follow the series and have not
started. A date somebody edited on its own left the series and keeps the
co-hosts it had. A date that happened keeps them because they did co-host
it.

**The hourly pass puts co-hosts on the rows it makes and never revisits
one.** So a co-host taken off a single date, through the event's own link
routes, stays off it.

**A date that already holds a link keeps it.** A confirmed link on a date
is left as it stands, edit rights included. A pending one is confirmed,
since both sides have now said yes to every date.

**Co-hosting is for public events**, as before: a series that is not
public takes no new co-host (409) and no grant of edit rights.

**Who speaks for a side** is `speaksForSeriesSide`: an admin of an active
patch, and on an unclaimed one the instance admin or a trusted contributor
the grant reaches. It is not `userSpeaksForNode`, whose reach into a patch
with admins of its own docs/adr/115 decided against. A caller who speaks
for neither side gets the 404 a series gives anyone who cannot edit it on
every write, and an empty list on the read.

**Placement counts a repeating event once.** The quilt's shared-event term
counted every linked date, so a co-hosted weekly night would have pulled
two patches together thirteen times over. It now counts distinct events
with a series as one, as tile size does
(docs/adr/2026-12-20-a-repeating-event-sizes-a-tile-once.md).

## API

- `GET /api/v1/event-series/{id}/links`: `{"links": [...]}`. The owner's
  side reads every row; a co-host's side reads its own; anyone else signed
  in reads an empty list. Each row carries
  `node_id`, `node_name`, `node_slug`, `node_status`, `status`, `can_edit`
  and `viewer_side` (`owner`, `linked` or `both`).
- `POST /api/v1/event-series/{id}/links` with `{"target", "can_edit"}`:
  the owner's side asks. A caller who speaks for both sides confirms by
  asking.
- `POST /api/v1/event-series/{id}/links/{nodeId}/confirm`: the co-host's
  side.
- `PATCH /api/v1/event-series/{id}/links/{nodeId}` with `{"can_edit"}`:
  the owner's side.
- `DELETE /api/v1/event-series/{id}/links/{nodeId}`: either side. The
  other side's admins are told once if the arrangement had been confirmed.

## Consequences

- The earlier record's consequence, that changing the weekday loses the
  co-hosts on the remade dates, no longer holds for a series co-host. It
  still holds for a co-host added on single dates.
- A co-host who stepped off one date is back on it if the owner later
  changes the weekday, because that date is a new row.
- Confirming federates an `Announce` for the next date only, the way
  creating a series federates its first date only.
- The table travels in an admin seamrip, confirmed rows only, and in a
  member one with the series, which is to say for an admin of the owning
  patch. It is kept on account deletion and a person's own requests are in
  their export.
- Ending a series deletes its links with it.
