# A patch may be in more than one place

Date: 2026-12-12. Status: accepted; the data and the API are built, the
settings editor, the patch page and the map follow once their layout is
chosen. Amends docs/adr/082 and the **Address** and **Map location**
entries in CONTEXT.md, which describe one of each per patch. Applies
docs/adr/002 and docs/adr/089 (the table travels), docs/adr/115 (who may
set it) and docs/adr/046 (a place is prose, never parsed).

## Context

A patch has one address and one map location, three columns on `nodes`.
An organisation with two venues can name one of them. Events were never
the gap: an event has its own location and marker, so a group that meets
in different places already says so per event.

The owner asked for several locations per patch and took the defaults
offered: the case is one organisation with several venues, a location is
a name, an address and a marker and nothing more, and an unclaimed or
suggested patch stays at one.

## Decision

**1. The first location stays on the patch.** `nodes.address`,
`nodes.latitude` and `nodes.longitude` keep meaning what they mean. Every
reader of them (the patch reads, the tree, listings and suggestions, the
ActivityPub actor, the snapshot another quilt keeps of a followed patch,
older clients) reads what it read before, and no row is backfilled.

**2. Each other location is a row.** `node_locations` holds a label, an
address, an optional marker and a position. ADR 082's rule holds per
location: the address is prose, the marker is a placed point, and naming
one never sets the other. A marker is both numbers or neither, in a CHECK
as well as in Go. A row with neither an address nor a marker is refused.
At most ten a patch.

**3. One write, the whole list.** `PUT /api/v1/nodes/{slug}/locations`
takes `{"locations": [...]}` in the order to keep. An entry carrying an
`id` keeps its row, one without is added, a row left out is removed, and
an id that is not this patch's is a 400 with nothing changed. Ids are kept
across reorders so that something may later point at a location, such as
an event choosing one.

**4. Two reads carry them.** `other_locations` on `GET
/api/v1/nodes/{slug}`, beside `node`, and on every row of `GET
/api/v1/nodes/tree`, which is the read the map draws from. Always an
array. They go only where the patch's own address and marker already go,
so they are gated by whatever gates that read. The paged `GET
/api/v1/nodes` does not carry them.

**5. The patch's own admins set them.** The handler asks for an active
admin role in the patch. An instance admin holding no role there is
refused (docs/adr/115), and an unclaimed patch has no admin, so it keeps
the one location its listing was given until it is claimed. A 403, not a
404, because where a patch is, is public. Audited `node.locations_set`
with a count and no addresses. Nobody is notified.

**6. They travel.** `node_locations` is in both seamrips: an admin one
carries every row, a member one the rows of patches that travelled. An
archive written before the table imports as patches with one location.

## Not decided here

- How the settings editor, the patch page and the map show several. Those
  are layout choices and wait on wireframes.
- Whether an event may pick one of its patch's locations.
- Hours, notes or a timezone per location. A patch keeps one clock
  (docs/adr/045).
- Federation. The actor still carries the first location only.

## Rejected

**Moving every location into the table**, the first included. It is the
tidier model and costs a backfill, a rewrite of every reader in decision
1, and a second meaning for `latitude` on the wire. Nothing needs it.

**A JSON column on `nodes`**, as `links` is. Links are never pointed at;
a location may be, and a row has an id.
