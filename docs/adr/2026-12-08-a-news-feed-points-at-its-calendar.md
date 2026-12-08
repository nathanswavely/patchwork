# A news feed points at its calendar

Date: 2026-12-08. Status: **accepted**; implemented. Amends docs/adr/031
(its rejection of RSS stands; this adds what happens when one is pasted
anyway). Applies the trust-scope record
(docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md,
decision 6: a suggestion's feed is read while the suggester is still on
the form).

## Context

The first feature request from a member asked for the suggestion form's
events-feed field to "accept RSS in addition to the Apple calendar style
link". "Feed" is the word people have for anything a site publishes on a
schedule, and an RSS address is the one they can find.

Docs/adr/031 rejected RSS as an inbound source, and that reasoning holds:
an RSS item has a publication date and no start time, and dates guessed
out of prose make wrong events, which are worse than none. Two caveats
came up on review. Some feeds do carry structured start times in
extensions (`mod_event`'s `ev:startdate`, xCal, vendor namespaces), so
"RSS carries no start time" is true of the format, not of every feed. And
the platforms that use those extensions publish ICS as well. Neither
changes the decision.

What the rejection missed is the person on the other end. Pasting an RSS
address got "could not read a calendar at that address" on the suggestion
form, or `parse ics: …` on a source, which sends them to check an address
that was fine. And the site that publishes an events feed is usually one
Patchwork can already read: Squarespace serves RSS of an events
collection whose JSON view is a source type, The Events Calendar on
WordPress publishes `/events/feed/` beside a list export, and many pages
carry schema.org Event markup.

## Decision

**1. A news feed is still never read as a calendar.** Nothing parses
items out of RSS or Atom.

**2. A pasted news feed is followed, once, to the site it names.** When an
address does not parse as ICS and is an RSS 0.9x/2.0, RSS 1.0 or Atom
document, its site link is read (the channel's `<link>` text; Atom's
`alternate` link), resolved against the feed's address, and kept only if
it is http(s) and is not the feed itself. That address goes through the
same detection a pasted page does (ICS, then The Events Calendar, then
JSON-LD, then the Squarespace JSON view) through the same SSRF-guarded
client. A site that is itself a news feed is not followed again.

**3. When the site has a calendar, the site becomes the address on file.**
The source's `url` and `type` are rewritten together, on `event_sources`
and on `aggregators`, so the address an admin reads in Patch Settings is
the one fetched, and later syncs read it by its detected type without
touching the feed again. The suggestion probe answers the resolved address
too, so `nodes.suggested_feed_url` holds the calendar and the reviewing
admin approves what will be attached. A source already attached under the
feed's address moves on its next sync; nothing backfills.

The feed vouches for its own site, and the admin vouched for the feed
(docs/adr/031), so following its link needs no new consent. The rewrite
is what keeps that visible. If the site is already attached to the same
patch, the sync fails with a message saying so and moves nothing, rather
than making two rows claim one address.

**4. When it does not, the failure says what the address is.** The error
is `NewsFeedError`: "this is a news feed (RSS or Atom), not a calendar"
and either the site it checked or that the feed names none. The suggestion
form answers it in words that point to the next step: try the site's
events page or its calendar (ICS) link. Every other failure keeps its old
message.

**5. The form says RSS works when its site does.** The feed field's hint
adds one sentence to that effect. Patch Settings' source explanation is
unchanged; its error now carries the case.

## Not done

- **Reading `ev:startdate`, xCal or vendor namespaces.** That would be
  structured data rather than guesswork, so it does not offend 031's rule,
  but no feed like that without ICS has been seen yet. If one is, a parser
  that reads those fields and refuses everything else is a small
  amendment here.
- **Following an HTML page's `<link rel="alternate" type="application/rss+xml">`**
  the other way. Nothing would be gained: a page is already probed for
  everything Patchwork reads.
