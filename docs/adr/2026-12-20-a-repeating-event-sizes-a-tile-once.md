# A repeating event sizes a tile once

Date: 2026-12-20. Status: **accepted**; implemented
(`internal/handler/tree_sizing.go`, `web/src/lib/quiltLayout.js`). Decided
by the owner from three options and a before/after sketch. Amends
docs/adr/015 (what counts as an event when a tile is sized); follows from
docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md.

## Context

A tile's size is earned activity (docs/adr/015):
`member_count + event_count + floor(follower_count / 3)`, against floors of
3, 10 and 24. `event_count` is every event row a patch has ever had.

A repeating event's dates are ordinary rows, made 90 days ahead and kept
once past. So one weekly night was 13 events the day it was made, which
clears the 3x3 floor alone, and one more every week after. On Lancaster on
2026-12-20, Dirty Ol' Tavern had 3 followers and one karaoke night: 30 rows
and a 3x3 tile. American Bar and Grill and House of Pasta were 2x2 for the
same reason.

## Decision

1. **A repeating event counts once toward tile size**, however many dates
   it has. `GET /api/v1/nodes/tree` sends `sizing_event_count` on every
   row: `event_count`'s own rule (active events the viewer may read, the
   patch's own and confirmed links into it) counted by distinct
   `COALESCE(series_id, id)`.
2. **`event_count` does not change**, and is still the number printed on
   the tile.
3. **A date taken out of its series counts as its own event**, since it has
   no `series_id` any more. A series split by a `from` edit is two.
4. **The map's cluster lead follows the same measure**
   (`web/src/lib/mapClusters.js`).
5. **A quilt that sends no `sizing_event_count` is sized by `event_count`**,
   so a neighbor on an older release, and a follow snapshot taken from one,
   draw as before.

## Considered options

- **Also count an imported run once** (a show's twenty performances from a
  feed): not taken. It could only be matched by title or by the feed's own
  id, it moved about a dozen Lancaster tiles, and a run of performances is
  closer to twenty events than to one.
- **Count events in a time window**: not taken. A weekly night is about 13
  events in any 90 days, so the tiles stay inflated, and counting upcoming
  events only would have made Dirty Ol' Tavern 4x4.

## Consequences

- On Lancaster the day this was decided, three tiles shrink (one 3x3 and
  two 2x2 to 1x1) and no other tile changes.
- `event_count` still grows without limit for a patch that imports a busy
  calendar. That is docs/adr/015's "upper floors are uncalibrated" and is
  left for its own decision.
