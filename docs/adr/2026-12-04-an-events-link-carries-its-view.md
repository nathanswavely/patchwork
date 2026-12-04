# An events link carries its view

**Status:** accepted, 2026-12-04. Amends docs/adr/033 for the events page
only; applies docs/adr/035.

## Context

The events page has date presets (Today, This weekend, Next week...), a
custom range, and the shared tag and search filter. None of it was in the
URL, so "what's on this weekend" and "live music this week" could not be
linked, bookmarked or posted, and a reload dropped the choice (#507).

docs/adr/033 made the filter standing module state that survives navigation
and is reset only by a reload. That still suits the quilt and the map, whose
view is a place on a canvas. An events list is a question with an answer
people pass around.

## Decision

The events page writes its view into its query string and reads it back on
arrival:

    /events?when=weekend&tags=live-music
    /events/my?from=2026-12-10&to=2026-12-24&q=open+mic

- `when` names a relative preset and stays relative: `when=today` is today
  for whoever opens the link, not the day it was copied. A custom range is
  `from`/`to` as dates, because dates are what it is. `tags` is a comma list,
  `q` the search text. Scope stays the path suffix (docs/adr/035).
- It is written with `replaceState`. Back leaves the page rather than
  stepping through every filter tried on it.
- A link that names any of these is the whole view: what it leaves out is
  off, so the sender and the reader see the same list. A bare `/events`, the
  nav link, keeps the standing filter as docs/adr/033 has it.
- A tag the vocabulary does not have is dropped on arrival, since it would
  draw no chip and could be neither seen nor cleared.
- The link preview (`internal/middleware/seo.go`) titles the list from the
  same parameters, and its `og:url` keeps them. Only what the server can
  vouch for reaches the title: a known preset, a real date, an approved tag.
  The search text never does, since the title is shown under the quilt's name
  wherever the link is posted.

The parse and serialize rules are `web/src/lib/eventsUrl.js` and
`internal/middleware/seo_events.go`; a preset added to one is added to both.

While the tag or search filter is on, the page loads every page of events
for the range (`lib/pages.js` `allPages`) rather than the first fifty. The
filter runs in the browser through each event's patch, so over one page it
could only find that page's matches, and said "No events match" when the
next page had them.

## Consequences

- A shared events link opens the list its sender saw, read against the
  reader's own today.
- The filter on the events page now changes the URL, and opening a filtered
  link replaces a standing filter the reader had. That is what following a
  link means; the nav link still leaves it alone.
- A filtered list is bounded by `allPages`' cap of 2,000 events per range,
  far above any quilt's upcoming calendar today. A server-side tag parameter
  on `GET /api/v1/events` would lift it, and is not built.
