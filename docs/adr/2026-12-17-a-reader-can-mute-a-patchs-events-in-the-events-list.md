# A reader can mute a patch's events in the Events list

Date: 2026-12-17. Status: **accepted**; implemented (migration
`20261217T154655_muted_event_patches`). Decided by the owner from
wireframes. Applies docs/adr/035 (scope lives in the URL),
docs/adr/086 (erasure) and docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md;
mirrors the rule `hide_ai_work` follows in
docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md.

## Context

The whole-quilt Events list (`/events`, `GET /api/v1/events` with no
`scope=my`) shows every public patch's upcoming events. A patch that posts
often, such as a trivia league with four nights a week, can fill it for a
reader who has no interest in that patch. My Quilt already answers "show me
only what I follow", but a reader browsing the whole quilt had no way to
leave one patch out.

## Decision

1. **A signed-in person can mute a patch's events.** One row in
   `muted_event_patches` (`user_id`, `node_id`, `created_at`). While it
   stands, that patch's events are left out of the whole-quilt Events list
   for that person.
2. **That list is the only thing it changes.** My Quilt (`scope=my`), a
   list that names the patch (`node_id`, `node_slug`), the patch's page and
   events room, an event's page, the ICS and RSS feeds, the embed, the map,
   the quilt and federation do not read it.
3. **It is done in SQL on the server**, because the list is paged and a
   filter in the browser would only find its own page.
4. **Nobody is told and nothing is logged.** No notification, and neither
   verb writes an audit line, because instance admins read that log. The
   list is the person's own: `GET /api/v1/users/me/muted-patches`, unpaged,
   and `PUT` / `DELETE .../{nodeId}`, both idempotent. `GET
   /api/v1/nodes/{slug}` states `viewer_muted_events`.
5. **Where it is offered.** "Mute events" and "Unmute events" in the
   patch's own menu, acting at once. The Events page's filter panel lists
   the muted patches at its foot with Unmute, and a line under the list
   says how many there are. A mute is not a filter: it is not counted on
   the filter button and Clear does not lift it.
6. **The quilt itself offers no per-patch hide.** The quilt shows every
   patch; a reader who wants fewer patches uses My Quilt, which shows the
   ones they follow. The last line of the patch menu, "Why can't I hide
   this?", says that and opens My Quilt. Two kinds of patch can already
   be hidden, as a kind and never one at a time: declared AI work
   (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md) and an amended
   lining (docs/adr/037). On those the line is "Hide patches like this"
   and opens the two switches under Discovery in Account settings.

## Boundaries

- Account deletion purges the person's rows (the tombstone means the
  `user_id` cascade never fires). The personal export lists them as
  `muted_event_patches`. They stay behind in a seamrip: they are one
  person's choice about one instance's list.
