# A short domain is a way in

Date: 2026-12-06. Status: **accepted**; implemented. Builds on docs/adr/042
(the patch profile is a window, one glimpse per room), docs/adr/094 (a
patch has one face), docs/adr/079 (a link rendered as an href is http(s)
only, checked at every write path) and
docs/adr/2026-09-18-counting-visitors-without-watching-anyone.md.

## Context

A patch's address is `lancasterpatchwork.org/patches/the-selvage`. That is
too long for an Instagram bio or a flyer, so the groups on a quilt keep a
Linktree beside their patch, and the Linktree is the one a stranger meets
first. A patch already holds what a link page holds: a name and a look, a
line about itself, a list of links, and its next events, which a Linktree
cannot keep current. Two things were missing. The address was long, and the
links were small text under About.

Read at phone width, the patch page was already in the right order (name,
description, Follow, links, events, members) and two screens long. What a
visitor off a bio link came to press was the weakest thing on it.

Looking at the links also found that nothing had ever checked them. `PATCH
/api/v1/nodes/{slug}` stored whatever JSON arrived under `links` and any
string under `website`, so a patch admin could put `javascript:` behind a
link on a public page.

## Decision

**1. A quilt may have a short domain, and it only redirects.**
`instance.short_domain` in `patchwork.yaml` names a second domain the
operator has pointed at the server. `https://short.example/the-selvage`
redirects to `/patches/the-selvage` on the main domain, and a longer path
carries over (`/the-selvage/events`). The redirect is the reverse proxy's
(`caddy.d/short-domain.caddy.example`); the app serves nothing on the
short name and the setting only tells it which name to print.

**2. Nothing is rendered on the short domain.** A link page served there
was the first design and was dropped. Session cookies and passkeys belong
to `instance.domain`, so nobody is ever signed in on a second name and
every Follow would be a hop to the main site anyway; a redirect lands a
signed-in person already signed in. A second surface is also a second copy
of every rule a patch page keeps (private patches, the moved-to pointer,
the unclaimed state, the amended-lining badge, the AI label), and this
project's recurring defect is one surface forgetting a rule another
enforces. The short URL does its work in the bio; after the tap nobody
reads the address bar.

**3. The redirect is temporary.** A browser keeps a permanent redirect for
good, and a short link printed on a flyer should follow whatever the short
domain does next.

**4. The patch page is the link page.** The website and the links are
drawn as full-width buttons in About, website first, then the list in the
order its admins keep. This is every visitor's page, not a view for
short-link arrivals: one page, one set of rules (docs/adr/094). A button
with no label says the host it goes to.

**5. The order of the list is the order of the buttons, and the editor
keeps it.** Patch Settings shows the links as the buttons the page draws.
Tapping one opens its label and address in place, with Remove inside the
open form. Reordering is a mode of its own, with an up and a down arrow
beside each button: it is the rare act, and there is no drag and drop to
build or to make reachable from a keyboard. Each change is one PATCH of
the whole list. A patch has at
most 20 links and a label at most 60 characters: it is one screen of
buttons, not a directory.

**6. Website and links are http(s) only, at every write path and again at
the href.** `normalizeLinkURL` (`internal/handler/node_links.go`) is the
rule: an address typed without a scheme gains `https://`, which is how
people type them and what the website field has always tolerated, and any
other scheme is a 400. It runs on patch creation, the patch PATCH, a
listing submission and the admin's unclaimed-patch create. A `links` value
that is not a list of `{url, label}` is a 400, never stored. Rows written
before the check are not migrated: the read drops a link that would be
refused today, and the page passes every address through `httpHref`
(`web/src/lib/links.js`) before it becomes an href, which also covers the
website column and a remote quilt's payload.

**7. Every patch has Share.** The patch page's overflow menu gains Share
for every reader, and Patch Settings shows the same thing beside the
links: the link (the short one where there is a short domain, the page's
own address where there is not), Copy, the phone's share sheet, and a QR
code with a PNG download. The QR code is drawn in the browser by a small npm
dependency (`qrcode-generator`, MIT, no dependencies of its own) loaded
only when a code is asked for.

**8. The link records nothing.** No token, no per-link click count, no
record of who shared or opened it. Linktree's analytics are the feature
this deliberately does not copy. The only count is the existing
visitor-count switch, which counts a page load of the patch route like any
other.

## What was left out

Considered against Linktree's basic features, and not built here:

- **Per-link click counts, embedded players, payment and tip buttons,
  email capture.** The first watches visitors, the second loads a third
  party's scripts into the page, the third needs a payment processor, and
  Follow already is the fourth. A link to a tip jar or a mailing list is
  still a link.
- **Icons for known sites, section headings, a featured link, links that
  appear and expire on a date.** Aligned and plausible; each is its own
  small decision and none was needed to replace a bio link.
- **A separate short handle.** The slug is the handle. A second name per
  patch is a second namespace to moderate.
- **Short links to one event.** `short.example/the-selvage/events` works
  already; a link to a single event wants its own record.

## Consequences

- An instance with no short domain changes in two ways only: links are
  buttons, and Share offers the page's own address.
- The short domain is deployment configuration. It is not an instance
  setting, is not in a seamrip, and a fork sets its own.
- `GET /api/v1/instance` gains `short_domain` (a string, empty when unset).
  A write of `website` or `links` that is not http(s) is now a 400, and a
  stored bare address is returned with `https://` in front once rewritten.
- Swapping the short domain later costs the printed flyers and nothing
  else, which is why the name should be tried in a bio before it is
  printed.
