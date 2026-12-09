# ADR: A quilt can name one patch to start in

Date: 2026-12-09. Status: accepted; implemented. Builds on docs/adr/014
(quilt identity in the database), docs/adr/040 (onboarding is statements)
and docs/adr/2026-12-07-joining-says-where-you-are-listed.md; applies
docs/adr/002, 023, 037, 068, 090 and
docs/adr/2026-12-04-a-signed-in-person-starts-on-their-own-quilt.md.

## Context

Issue 583. On a young quilt almost every patch is unclaimed, and an
unclaimed patch has no members, no noticeboard, no proposals and no
charter anyone adopted. A technical reader spent two hours on the
reference quilt and came away asking why a patch needs governance, how to
become a member, what membership gets you and where noticeboards and
proposals are. All of it is built. None of it was anywhere they could
stand.

More prose does not fix this (issues 584 and 585 are about there being
too much already). A room does. The owner's answer is to make the quilt
itself a patch on the quilt: an ordinary patch, with a noticeboard and
real proposals about the place, that anyone can join. That patch is his
to create. What the software lacks is a way for a quilt to point a
newcomer at it.

## Decision

**1. One setting: the home patch.** `home_patch` in `instance_settings`
holds one patch's id. An instance admin sets it at Admin → Quilt settings
by slug (`home_patch` on `PATCH /api/v1/admin/settings`; `""` clears it).
It is empty by default, and with it empty nothing anywhere changes. The
id is stored and not the slug, so the setting never comes to mean a
different patch.

**2. It is an ordinary patch.** The setting changes what two first-run
surfaces offer and nothing else. The patch gets no type, no badge, no
power, no place in the layout and no line on its own page. Nothing in
the handlers reads the setting except the two settings reads. Patches
stay flat and equal.

**3. The offer is made only when it would be true.** `homePatchState`
(`internal/handler/home_patch.go`) is the one place the rule is written.
The patch is offered when it is active, not removed, public, has no
`moved_to`, takes members by `open` or `approval_required`, and is not
hidden by the quilt's own amended-lining policy. Otherwise the public
read says nothing:

| The home patch is | Offered | Why |
|---|---|---|
| private | no | a newcomer could not have found it |
| unclaimed | no | nobody is there, which is the problem being answered |
| archived, removed or gone | no | there is nothing to join |
| moved (`moved_to`) | no | it declines joins and points away (docs/adr/090) |
| invitation only | no | an offer nobody can take is not one |
| amended lining, and the quilt hides those | no | the quilt's own policy keeps it out of discovery (docs/adr/037) |

The admin write refuses a patch in any of those states with the reason,
so a setting is never saved that silently does nothing. A patch can
change afterwards, so the admin read states `offered` and `reason`, and
Quilt settings shows the reason in words. A dangling setting is not
cleared by the software: it offers nothing, breaks nothing, and starts
working again if the patch does.

**4. The viewer's own standing is read by the client.** The public read
cannot know the viewer. `homePatchOffer` (`web/src/lib/homePatch.js`) is
a pure function over three reads a client already makes: the instance,
`GET /api/v1/nodes/{slug}` and the person's memberships. No offer to
someone who is a member or admin there, has asked, has been invited
(they answer on the patch's page), is banned from it, or hides amended
linings while the patch wears one. The server stays the authority: the
join endpoint refuses a banned person whatever a client draws.

**5. Two offers, no tour.**

- **Welcome**, after signup: one card under the first paragraph. The
  patch's name, one sentence, one button.
- **An empty My Quilt**: one more way out under "Find patches" and
  "Browse the whole quilt", on the quilt and not again in the list docked
  beside it. It leaves with the empty state, so it is not a prompt and
  stores no dismissal.

The intro card for signed-out visitors is left alone: its job is the
account, and a second ask on a card that small is a tour. About gets one
line, written in the report and not here, because another branch is
rewriting that page.

**6. The join is the ordinary join.** The button opens the join sheet:
the same component, endpoint and listing choice as the patch page.
Nobody is joined at signup. On an `open` patch the button says "Become
a member" and the person lands in the patch. On an `approval_required`
patch it says "Ask to become a member", the card says the admins approve
new members, and the person stays where they were with "Request sent".

**7. It is the place to talk about the quilt, never the place that runs
it.** The quilt's government is not a patch's: the Label says who runs
the quilt (docs/adr/023), and no vote in any patch makes an instance
admin or changes an instance setting. So the first-run copy says the
patch is "for talking about" the quilt and uses no word of running,
deciding or governing it. Welcome already states who stewards the quilt,
from the Label, on the same screen. The admin control says in so many
words that joining gives nobody a say over the quilt's settings or its
admins. What the patch's own proposals decide is the patch. If its
members vote that the quilt should do something, that is a request to
the stewards, and the patch's charter is where to say so (the setup
checklist in the report asks the owner to).

**8. The offer never says "join" and never repeats the quilt's name.**
Raised by the owner on the first screenshots: a person creates an
account on Lancaster Arts Patchwork, and the first thing they see is
"Join Patchwork Lancaster". They just did. The intro card calls making
an account "Join", and a patch about the quilt will usually be named
after it, so the two acts shared a verb and nearly a name. The offer
keeps them apart with words the app already has: an account is created,
and a patch is something a person "becomes a member" of (the join
sheet's own title, the patch page's own button). The sentence says "a
patch for talking about this quilt itself" and leaves the quilt's name
out. A test holds both. What the software cannot settle is the patch's
own name; the report asks the owner to pick one that names a room and
not the site.

**9. A fork does not inherit it.** `instance_settings` already stays
behind at the seamrip boundary ("the fork sets its own name, policy, and
icon"), and this key stays with it. The patch itself travels like any
other, members and all. Pointing newcomers at it is a statement by the
people who run a quilt about where that quilt talks about itself, and a
fork is by definition run by other people. An import also gives every
row a new id, so an inherited value would dangle.

## API

- `GET /api/v1/instance` gains `home_patch`: `null`, or `{slug, name,
  membership_policy}` when the patch is offered.
- `GET /api/v1/admin/settings` gains `home_patch`: `null`, or `{slug,
  name, membership_policy, offered, reason}`. `reason` is empty when
  offered, else one of `private`, `unclaimed`, `archived`, `gone`,
  `moved`, `invite_only`, `amended_lining_hidden`.
- `PATCH /api/v1/admin/settings` accepts `home_patch`: a slug, or `""`
  to clear. Unknown slug is a 400; a patch that would not be offered is
  a 400 naming why. Audited `admin.home_patch_set`.

## Rejected

- **Auto-join at signup.** A membership is a public fact about a person
  (docs/adr/006) and the one act that places them under a patch's rules
  (docs/adr/040). It also makes the patch's member count the quilt's
  account count, which says nothing.
- **A special patch type**, or a badge on the patch. The first hierarchy
  on a quilt would be "the patch above the others", and a badge is that
  hierarchy drawn.
- **A hardcoded slug or name.** White-label from day one.
- **A sample or demo patch with invented members.** A seeded quilt says
  it is a seed (docs/adr/2026-12-04-a-seeded-quilt-says-it-is-a-seed.md).
  Fake people in a real quilt's member list is the thing that rule
  exists to prevent, and it would teach a newcomer nothing true.
- **A read-only example opened from About.** A third explaining surface
  (docs/adr/068) that passes neither part of its test, and a picture of
  a room where the complaint was that there was no room.
- **Following in place of joining.** Following is what a newcomer
  already finds. The questions were about membership.
- **A viewer-specific server read.** `/instance` is public, cross-origin
  and fetched once. Making it answer per viewer would put a person's
  standing in a response other quilts read.
- **Several home patches, or one per tag.** That is discovery mode
  (docs/adr/075), which exists.

## Consequences

- A quilt whose home patch goes quiet is offering newcomers an empty
  room. The software cannot tell. It is the stewards' to keep or clear.
- The offer disappears for a viewer who hides amended linings if the
  home patch amends its own. That is the setting doing what it says.
- Native clients get the public fact and must apply decision 4
  themselves; the release note says so.
