# No location is the main one

Date: 2026-12-12. Status: accepted. Amends
docs/adr/2026-12-12-a-patch-may-be-in-more-than-one-place.md on the same
day: its decisions 3 and 4 change shape and its "first location and other
locations" reading is withdrawn. Amends docs/adr/078 (one marker a patch)
and the **Address** and **Map location** entries in CONTEXT.md.

## Context

The first record kept a patch's address and marker as its location and
added a list of others beside it. Shown three wireframes of the settings
editor, the owner chose the one with a single list: "not having a primary
location". An organisation with a gallery and a studio does not rank them.

## Decision

**1. A patch's locations are one list of equals.** Each has a name, an
address and an optional marker, and the only order is the one the patch's
admins keep. No surface calls one of them main, and none draws one
differently.

**2. Storage is not part of that.** The first in the order still lives on
the patch (`nodes.address`, `latitude`, `longitude`, and a new
`nodes.location_label` for its name) and each later one is a
`node_locations` row. That is for readers older than the list: the
ActivityPub actor, another quilt's snapshot of a followed patch, listings
and suggestions, older clients. They read the first in the order and
nothing was backfilled. Moving every location into the table stays
rejected for the reasons the first record gives.

**3. One read, one write, the whole list.** `locations` on `GET
/api/v1/nodes/{slug}` and on every `/nodes/tree` row replaces
`other_locations`, which no release carried. It is every location in
order, always an array; the first has an empty `id` because it is not a
row. `PUT /api/v1/nodes/{slug}/locations` takes the whole list: the first
entry is written onto the patch and the rest are rows, kept by `id`,
added without one, removed when left out. An empty list leaves the patch
with no address and off the map. At most ten.

**4. An id names a row, not a place.** Moving a location to the top ends
its row, and the one it displaced gets a new one. Nothing points at a
location yet. When something does (an event choosing one), this is the
decision to revisit, and the answer is probably the move into one table.

**5. The patch's own fields still work.** `address`, `latitude` and
`longitude` on the patch's PATCH, at creation, on a listing and on an
unclaimed patch all still set the first location, which is how an
unclaimed patch keeps exactly one. Who may write the list is unchanged:
the patch's own admins.

**6. Every surface draws all of them.** Patch Settings keeps one list
with add, edit, reorder and remove. The patch page lists each. The map
draws a full marker for each, in the patch's colour with its motif, and
pointing at one lights all of that patch's markers and its card. A patch
is in view when any of its markers is, and the cards list still shows it
once.

## Not decided here

Whether an event may pick one of its patch's locations; hours or notes
per location; federation of more than the first.
