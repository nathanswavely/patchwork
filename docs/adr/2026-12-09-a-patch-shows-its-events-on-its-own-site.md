# A patch shows its events on its own site

Date: 2026-12-09. Status: **accepted**; the patch embed is implemented, the
tag and quilt embeds are designed only. GitHub issue 588. Builds on
docs/adr/031 (a patch's public feeds), docs/adr/045 (an event's wall
clock), docs/adr/079 (an event's own link),
docs/adr/2026-09-18-counting-visitors-without-watching-anyone.md and
docs/adr/2026-12-04-a-tag-and-the-quilt-keep-a-calendar.md.

## Context

A group that keeps its events here still types them again on its own
website, or forgets to. A food bank, a congregation, a union local and a
venue all have a site with an events page that is out of date. A patch has
ICS and RSS feeds, which a calendar app reads and a web page does not.
Listing services solve this with a widget, and the widget is how they watch
every site it sits on: a script from their domain, a cookie, a count.

The shipped privacy policy says this site runs no analytics scripts and
sets one first-party cookie. A person reading a food bank's website has not
come here at all, so whatever is drawn there has to keep that promise more
strictly than the site itself does.

Looking at framing found that the app sent no framing header of any kind.
Any site could draw a signed-out copy of the whole quilt in a frame.

## Decision

**1. The embed is a framed page, and only that.**
`GET /embed/patches/{slug}/events` answers with one HTML document: markup,
one inline stylesheet and this site's typeface. There is no script in it, it sets no cookie, and
the handler never reads who is asking, so a session changes nothing and
every visitor gets the same bytes. The host pastes one `<iframe>`.

Static markup the host pastes was rejected: it is out of date the day after
it is pasted, which is the problem this exists to remove. A site that would
rather render events itself already has the RSS and ICS feeds.

The cost of no script is that the frame cannot grow to fit. The snippet
gives it a height for five events on five days and the page scrolls inside
it when a title wraps. Resizing needs a script on both pages talking to each other, and a
script on the host page is the thing refused.

**2. It shows what a signed-out reader of that patch's events sees.** The
rows come from `publicNodeEventsSince`, which is the query the ICS and RSS
feeds already ran, moved into one function the three share. Public events
only, the patch's own and its confirmed co-hosted ones, never through a
private owner. The window differs: the feed goes back thirty days, the
embed keeps what has not started and what has started and names an end
still to come.

**3. Which patches answer.**

| Patch | Answer |
|---|---|
| public and active | its events, 200 |
| public and active, nothing coming up | "No upcoming events." and the link back, 200 |
| moved (`moved_to`) | unchanged; the link back lands on the page that carries the pointer |
| private | not found |
| unclaimed | not found |
| archived or removed | not found |
| no such slug | not found |

The four refusals and the unknown slug are one response, byte for byte and
header for header: a 404 whose page says "No events to show." and never
names the slug. The route cannot be asked whether a patch exists.

An unclaimed patch is refused although its feed is served. The embed says
"these are our events" on a site its owner runs, and nobody runs an
unclaimed patch. It is also a plain reason to claim one.

**4. A row.** The list is laid out as the app's own events list is: a
heading per day ("Thu, Dec 10") over a rule, and under it each event's
start time at the wall clock of where it happens, its title linked to the
event here, where, "With {patch}" when the event belongs to a co-host, and
the event's own link (`event_url`) in the words the event page uses. The
zone is named only when it is not the patch's own, since the reader is on
the patch's site and assumes its clock. The year is printed only when it is
not this one. The end time is not shown, as in the app's list.

An event that says it is paid
(docs/adr/2026-12-09-an-event-may-say-it-is-paid.md) carries a muted "Paid"
pill beside its title, as its row does in the app. An event that has not
said carries nothing: unsaid never means free and no row says "free". The
first draft of this record said the field did not exist; it landed on main
the same day and the row was added before this merged.

**5. How many, and more.** Five by default, `?limit=` from 1 to 20. When
there are more, "More events" opens the patch's events page here. The last
line is always "{patch} on {quilt}", linked to the patch. Every link opens
a new tab, and none performs an action.

**6. Appearance.** It looks like the quilt, not like a generic widget. The
first build drew a neutral card with a colored bar down the side of each
date, and the owner sent it back: it read as machine-made and as nobody's.
The page now takes Liquid Textile's foundation tokens (the warm neutrals in
light and dark, the primary color for the time, square corners) and its
body face, Space Grotesk, in about twenty-five lines of its own CSS. The
vendored files are not loaded and not edited; the values are copied, so a
token change there is a change to make here.

The face is served by `GET /embed/font.woff2`, the bundled latin file with
`Access-Control-Allow-Origin: *`. A sandboxed frame is another origin to
the browser, a font is only shared across origins with that header, and
the app's own copy under `/assets/` does not send it. It is one more
request to this site and to nowhere else.

`?theme=light|dark` fixes the colors; without it the page follows the
visitor's own setting. The snippet asks for light, since most sites are
light whatever the visitor prefers. `?accent=` takes six hex digits and is
the small square beside the patch's name in the last line, where the app's
own bar puts the identity color. The settings page fills it in. It is a
parameter and not read from the patch because the fabric wall lives in the
frontend. A parameter that does not parse is ignored, never an error: an
error would be drawn in the middle of somebody's website.

**7. Headers.** The embed sends `Content-Security-Policy: default-src
'none'; style-src 'sha256-…'; font-src 'self'; base-uri 'none';
form-action 'none';
frame-ancestors *; sandbox allow-popups allow-popups-to-escape-sandbox`,
`Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff` and no
`X-Frame-Options`. The sandbox is sent by the server as well as written in
the snippet, so a host who strips the attribute still gets a frame that
cannot run a script or hold a cookie. The snippet's
`referrerpolicy="no-referrer"` keeps the address of the host's page from
being sent here.

The app now forbids being framed: `middleware.NoFraming` wraps the SPA
handler with `X-Frame-Options: DENY` and `frame-ancestors 'none'`. Allowing
framing "for this route only" meant nothing while everything allowed it.

**8. Caching and limits.** `Cache-Control: public, max-age=300` and an
ETag over the rendered page, as the feeds do. There is no rate limit, as
the feeds have none: a limiter keyed on address would hold the addresses of
a host site's visitors, and a congregation behind one router would trip
it. The cost of a request is bounded instead, two indexed reads and at most
twenty rows.

**9. The visitor counter does not see it.** The counter wraps the SPA
handler and the embed is registered outside it, so a frame load is never
hashed and never counted, with the switch on or off. Nothing counts embed
views anywhere. The privacy policy gains a paragraph saying so; it is bound
to `internal/handler/embed.go` the way the visitor-count paragraph is bound
to `usage.go`.

**10. Where an admin gets it.** Patch Settings, under the share link, for a
public patch: the snippet, a light or dark choice, Preview and Copy. It is
not in the Subscribe panel, which every reader sees.

**11. On for every public active patch, with no switch.** The same events
are already public as RSS, so a switch would protect nothing, and a stored
setting would need a boundary decision and a place in a payload a form
spreads back.

**12. Nothing is stored.** No table, no column, no setting. Nothing new
travels in a seamrip and nothing federates. A fork answers at its own
domain, so a pasted snippet keeps pointing at the quilt it was copied from
until somebody changes it.

**13. Patch first.** A tag and the whole quilt can have the same page
later, at `/embed/tags/{name}/events` and `/embed/events`, from
`discoveryFeedEvents`. They wait because nobody owns a tag's website, and
because a quilt-wide list on another site is discovery and has to decide
what the lining policy does there.

## Rejected

- **A script tag that fetches JSON from the visitor's browser.** It runs
  our code in somebody else's page, where it could read anything, and the
  privacy policy says there is no such script.
- **Counting views per embed.** It is watching the visitors of another
  site, and no patch asked how many there were.
- **oEmbed.** It exists so a third party can ask us for markup to inject.
  The frame needs no discovery step.
- **An API key or a per-patch token in the address.** The events are
  public; a key would only make them someone's to lose.
- **Reading the session to show "going" or members' events.** A frame that
  knows who you are on another site is cross-site tracking by another name.

## Consequences

- A new way to render events exists outside the SPA. When the events list
  gains a public fact about a row, as it did with Paid, the embed row is a
  second place to add it.
- An event's title, place and co-host reach a page the patch does not
  moderate. They were already in the feed.
- A site already framing the whole app, if any did, stops working.
