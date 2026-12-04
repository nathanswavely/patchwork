# A tag and the quilt keep a calendar

Date: 2026-12-04. Status: **accepted**; implemented (issue #506). Applies
docs/adr/031 (outbound feeds), docs/adr/037 (amended linings),
docs/adr/093 (the calendar is the reminder), docs/adr/114 (suggested
tags), docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md
(event tiers) and docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md.

## Context

A person can subscribe to one patch (`GET /api/v1/nodes/{slug}/events.ics`
and `.rss`) or to their own patches through the personal My Quilt feed.
Nobody can put "every live music event in town" on a calendar, and someone
who has not picked any patches yet has no feed at all.

Other local events apps answer this with "follow a category, get a push".
docs/adr/093 decided against that: a notification follows an obligation,
and for an event the calendar is the reminder. A feed per tag gives the
same reach through the mechanism that ADR chose, with no new table,
preference or notification type.

## Decision

1. **Two new feeds, beside the patch's.** `GET /api/v1/tags/{name}/events.ics`
   and `.rss` carry one tag's events; `GET /api/v1/events.ics` and `.rss`
   carry the whole quilt's. Both are anonymous and unauthenticated, like the
   patch feed.

2. **A feed is the public events list as a signed-out reader gets it.**
   Public events only, of public, live patches (`active` or `unclaimed`,
   not removed). The tier is decided by `eventVisibleSQL` with no viewer,
   the one predicate the listings already use, which answers public-only.
   The patch's `follower_permissions.events` ceiling only ever narrows the
   `followers` tier, which a reader with no relationship never reaches, so
   it has nothing left to read down. A private patch is out because this is
   discovery, and a private patch is unlisted. A test holds the quilt feed
   to `GET /api/v1/events` as an anonymous caller sees it, so the two cannot
   drift.

3. **The quilt's lining policy applies; nobody's personal switch can.** The
   per-person filters (hide amended linings, hide declared AI work) belong
   to a viewer, and a calendar app polling a URL is nobody. So a feed
   applies exactly what the signed-out list applies: where the instance
   setting `hide_amended_linings` is on, a diverged patch's events are left
   out (strictest wins, docs/adr/037, and the quilt's half is the only half
   a feed can know). A patch declaring `ai_work` stays in, because there is
   deliberately no instance-wide filter for it to obey. A person who wants
   those filters applied subscribes to the patches they chose, or to My
   Quilt.

4. **Only an approved tag has a feed.** The path is normalized the way every
   tag write is (`normalizeTagName`) and looked up with `status =
   'approved'`. A pending or rejected word answers 404, the same answer as
   a word nobody has used, so a feed URL cannot be used to learn what has
   been suggested (docs/adr/114). An approved tag nobody wears yet is a
   valid, empty calendar.

5. **A tag feed is the union of the tagged patches' own feeds.** The patch
   feed already carries confirmed co-hosted events (docs/adr/032), so the
   tag feed does too: a gig a tagged band co-hosts at an untagged venue is
   on the music calendar. Only through a co-host that discovery itself
   lists, though: public, live, and not hidden by the lining policy. A
   private patch cannot pull an event into a discovery feed with its tag. A
   link never widens who may read an event, so a co-hosted event that is
   not public stays out, link or no link.

   This is wider than the events page's tag filter, which matches an event
   by its hosting patch only, because the list does not carry links. The
   feed is the better answer, and aligning the page is a separate change.

6. **One renderer, one identity.** The new feeds go through the same
   `writeICS` and `writeRSS` the patch feed uses (the RSS renderer was
   pulled out of `NodeRSSFeed` for this). An item's ICS UID and RSS GUID are
   `{event id}@{domain}` in every feed, so an event subscribed to through a
   patch and through a tag is one calendar entry, not two.

7. **Same window, same cap, no server cache.** Events from 30 days back,
   soonest first, at most 500, which is the patch feed's rule. On a busy
   quilt the cap cuts the far end of the year, not the next few weeks, and
   the window moves forward on its own. Calendar apps poll each URL every
   fifteen minutes to a few hours; each poll is one indexed query of at
   most 500 rows plus an encode, which a Raspberry Pi 4 answers in
   milliseconds. The response carries the existing content ETag and
   `Cache-Control: public, max-age=300`, so an unchanged feed costs a 304.
   An in-process cache is not added: it would be a second copy of what the
   database already answers quickly, and something to invalidate on every
   event write. If a quilt ever shows otherwise, a cache keyed by path in
   front of `discoveryFeedEvents` is the place for it.

8. **Offered on the events page.** `SubscribeFeeds` takes a `tag`, and with
   neither a slug nor a tag it offers the quilt's feed. The events page
   shows it behind a Subscribe button: one tag's feed per selected tag,
   the quilt's when no tag is selected. Not on My Quilt, which has its own
   private calendar in Account settings. The text search and the date
   filter do not narrow a feed; the hint says what the feed carries.

## Consequences

- The four routes are anonymous GETs; nothing new to gate, store or carry
  in a seamrip.
- A tag rename changes a tag feed's URL. A subscriber to the old name gets
  a 404 and resubscribes; there is no redirect, as there is none for a
  patch slug.
- A quilt that turns `hide_amended_linings` on drops those events from
  every subscriber's calendar at the next poll, as it drops them from the
  page.
