# A patch can change its address

Date: 2026-12-07. Status: **accepted**; implemented. Amends
docs/adr/2026-12-06-a-short-domain-is-a-way-in.md, which held that the slug
is the handle and turned down a second one.

## Context

A patch's slug is made once, from its name, when the patch is created, and
until now nothing could change it. With a short domain that word became the
part of the link a group actually prints: `lncstr.pw/torn-do-torn-do` is in
an Instagram bio and on a flyer. A name that slugs badly, a name that
changed, or a group that wants a shorter link had no way to fix it.

The short-domain record considered a separate short handle and refused it:
a second name per patch is a second namespace to moderate. That still
holds. The question here is the other one: can the one handle change?

A slug is not only a page address. It is the short link, every page under
`/patches/{slug}`, every API path under `/api/v1/nodes/{slug}` (the
subscribable `events.ics` and `events.rss` feeds among them), the patch's
fediverse handle (`acct:{slug}@domain`, and `preferredUsername` on its
actor), and the slug other quilts store in their `remote_follows`. A
rename that left any of those pointing at nothing would break exactly what
the patch had handed out.

## Decision

**1. A patch's admins may change its slug.** It is a field on
`PATCH /api/v1/nodes/{slug}`, under the same gate as every other field of
the patch (its admins, or an instance admin). Patch Settings has it under
Share link, where the field reads as the link it makes. The rename is
audited as `node.slug_changed` with the old and new address. Nobody is
notified: nothing anybody holds stops working.

**2. An address a patch gives up keeps leading to it, for good.** It goes
into `node_slug_history`. `middleware.RetiredSlugs`, which sits directly in
front of the router, rewrites an API request for an old address to the
current one, so every `{slug}` route answers without knowing renames exist,
and redirects a page load under `/patches/` there (302, path and query
kept). WebFinger resolves an old handle to the same actor. The patch's AP
actor id and its governance repository are keyed by its id and never
moved. Inside the app, a page that was reached on an old address moves the
address bar to the current one once it has loaded the patch.

One check, in one place, was the point. Two dozen handlers read a slug from
the path, and a fallback added to each would have been missed in one, and
a renamed patch would have worked everywhere except that page.

**3. An old address is nobody else's.** A new patch is never given one, a
person cannot take one as a username (people and patches share the
`acct:` namespace and people win, so that would take the patch's old handle
over), and another patch cannot rename itself to one. The patch that gave
it up may take it back, which removes it from the history.

**4. Addresses are lowercase letters, digits and single hyphens, 2 to 60
characters**, the shape `generateSlug` makes. `new` and `tree` are refused,
because `/patches/new` and `/api/v1/nodes/tree` already mean something. So
is any address held by another patch, retired by another patch, or used as
a username. The settings form lowercases as it is typed and turns a space
into a hyphen; anything else is the server's to name.

**5. A patch holds at most ten old addresses.** Every one is a name nobody
else can have, so an unlimited history would let a patch rename its way
through a list of names to keep them from others. At the cap it can still
go back to one it holds.

**6. The history stays behind in a seamrip.** An old address is kept so that
links printed for this domain keep working. A fork answers at another
domain, where nothing was ever printed.

## What was left out

- **A separate short name.** Still refused, for the reason the short-domain
  record gave.
- **Releasing an old address.** No control lets an admin give one up for
  another patch to take. If a retired address has to go, for moderation or
  a dispute over a name, that is a deliberate act nobody has needed yet.
- **Telling followers on the fediverse.** Renaming a patch does not send an
  `Update` activity, and neither does changing its name. Remote servers
  refetch the actor, whose id did not change, and pick up the new handle.
- **Rewriting stored notification links.** They still say the old address,
  and the redirect takes them to the new one.

## Consequences

- `PATCH /api/v1/nodes/{slug}` accepts `slug`. Sending the current one is not
  a rename, so a form that spreads the node back is harmless. A bad shape is
  a 400 and a taken, reserved or over-cap address is a 409, and either one
  refuses the whole edit before anything in it is written.
- Every request under `/api/v1/nodes/`, `/api/v1/admin/nodes/`,
  `/embed/patches/` and `/patches/` costs one primary-key lookup in
  `node_slug_history`, which is empty on most patches.
- The prefixes are a list, so a `{slug}` route registered outside them would
  404 a renamed patch's old address while every other page worked. The events
  embed landed that way, and its address is pasted into other people's
  websites, the one a patch can least go round and update.
  `TestEverySlugRouteFollowsARename` walks the route table and fails the
  build on the next one.
- A response to a request made on an old address names the current slug,
  and a client that stored the old one keeps working without noticing.
