# A cancelled event stays and says so

Status: accepted, 2026-12-23.

Applies docs/adr/093 and
`docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md`.

## Context

The only way to call an event off was to delete it. A deleted event is gone
from every list, so somebody who planned to come finds nothing and cannot
tell a cancelled night from a page that failed to load. And a co-host never
deletes: a person who runs a venue's weekly open mic as a co-host, and is
sick one week, had no way to say that week is off. The maintainer raised
that case and chose a mark over a co-host's delete.

## Decision

1. **An event may be marked cancelled.** `events.cancelled_at` is the time
   the mark was made, NULL for an event that is on. The row stays. Every
   list, page and feed that showed the event still shows it, and says it is
   cancelled.
2. **Whoever may edit that one event may mark it**, and take the mark back:
   `cancelled` (`true` | `false`) on `PATCH /api/v1/events/{id}`, through
   the direct door or as a co-host with edit rights. A suggester whose edit
   would re-enter review may not (403), and an event still waiting in the
   queue takes no mark (409). An imported event is read-only like any other
   field of it, until detached.
3. **One date of a repeating event is marked like any single edit**: the
   date leaves its series, so a later change to the rule does not rewrite
   it, and the series does not make that date again. There is no mark on a
   series; ending a series is how the later dates stop.
4. **Nobody is notified**, as for an edit or a deletion (docs/adr/093).
   Telling people is the host's job. The record is right when somebody
   looks.
5. **Feeds and the embed put "Cancelled: " in front of the title**
   (`feedTitleSQL`), since a calendar app shows a title and little else.
   The event keeps its UID, so a subscribed calendar updates the entry it
   already has.
6. **Nothing else reads the mark.** Counts, tile size, placement, going
   marks and co-host links are as they were. It is not federated.

## Consequences

- `cancelled_at` is on every event payload, `null` when the event is on.
- It travels in both seamrips and the personal export with its row.
- Audited as `event.cancel` and `event.uncancel`, beside the edit's own
  `event.update`.
- A cancelled date of a series keeps its co-hosts, so it still shows on
  each co-host's calendar with the mark.
- An imported event that its source calls off is whatever the source's
  feed says; the sync does not write this column.
