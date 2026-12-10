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

**2. It is an ordinary patch.** The setting gives a new account one
follow and gives the patch nothing: no type, no badge, no power and no
line on its own page. The handlers that name it are listed in a test
(`TestOnlyTheSettingsReadsConsultTheHomePatch`): the two settings reads,
the two signup doors, and the layout, which only subtracts (decision 6).
Patches stay flat and equal.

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

**5. A new account starts by following it.** Both doors an account is
made through (`CompleteSignup`, `RedeemInviteLink`) call
`followHomePatch`, which writes one active `follower` row when a home
patch is set and offered, and nothing otherwise. So a new person's quilt
holds one real patch from the first minute, and Welcome asks for nothing.
It says so in one sentence, read from the person's own memberships: "Your
quilt starts with one: {name}, a patch for talking about this quilt
itself. Unfollow it any time." A person should not find a patch on their
quilt that nobody told them about. The audit line is the ordinary
`membership.follow` with `{"at":"signup"}`. Nobody is notified, as for
any follow. Accounts that already exist are left alone.

This is a follow and never a membership, and the difference is the
decision. The owner asked for everyone to be joined automatically, which
is the simplest thing to build, and it was set aside for what it does to
the patch it is meant to show off:

- Quorum is votes cast against eligible members. With every account a
  member and most never opening the patch, no proposal with a quorum
  above zero would carry.
- A tile's size follows member count, so the patch would be the largest
  on the quilt for no reason but the account count, and shared members
  would draw it toward every other patch.
- A membership is listed on the person's public profile unless they hide
  it. The join sheet was changed two days before this record so that
  people choose that
  (docs/adr/2026-12-07-joining-says-where-you-are-listed.md); a
  membership made at signup skips the sheet.
- A notice sent with "tell members" would ring every account.

A follow has none of those: no vote, no place on a profile, no weight in
the tile's size. The members are then people who chose to be, which is
what makes the patch worth looking at.

**6. Its follows do not place it.** Shared followers count once each
toward placement affinity. Every new account follows the home patch, so
those follows say nothing about a shared audience, and counting them
would draw it toward every patch anybody follows. `tree.go` leaves the
home patch out of the shared-follower term and out of nothing else: its
members and its events place it like any patch's. This is the one place
the setting touches the quilt, and it only removes an effect the setting
itself would have caused.

**7. Membership is the ordinary join.** On the patch's page a follower
sees "Become a member", as on any patch, and it opens the join sheet
with its listing choice. For an account made before the setting, or a
person who unfollowed, an empty My Quilt carries one more way out under
"Find patches" and "Browse the whole quilt": the patch's name, the same
sentence, and "Become a member" (or "Ask to become a member" where the
patch approves its members, followed by "Request sent"). It is on the
quilt and not again in the list docked beside it, leaves with the empty
state, and stores no dismissal. The intro card for signed-out visitors
is left alone, and About gets one line, written in the report, because
another branch is rewriting that page.

**8. It is the place to talk about the quilt, never the place that runs
it.** The quilt's government is not a patch's: the Label says who runs
the quilt (docs/adr/023), and no vote in any patch makes an instance
admin or changes an instance setting. So the first-run copy says the
patch is "for talking about" the quilt and uses no word of running,
deciding or governing it. Welcome already states who stewards the quilt,
from the Label, on the same screen. The admin control says only what
the setting does (the owner cut a longer note that also said what the
patch does not decide, 2026-12-10). What the patch's own proposals decide
is the patch. If its
members vote that the quilt should do something, that is a request to
the stewards, and the patch's charter is where to say so (the setup
checklist in the report asks the owner to).

**9. The offer never says "join" and never repeats the quilt's name.**
Raised by the owner on the first screenshots, when Welcome still carried
a card with a button: a person creates an account on Lancaster Arts
Patchwork, and the first thing they see is "Join Patchwork Lancaster".
They just did. The card is gone (decision 5), and the rule outlived it. The intro card calls making
an account "Join", and a patch about the quilt will usually be named
after it, so the two acts shared a verb and nearly a name. The offer
keeps them apart with words the app already has: an account is created,
and a patch is something a person "becomes a member" of (the join
sheet's own title, the patch page's own button). The sentence says "a
patch for talking about this quilt itself" and leaves the quilt's name
out. A test holds both. What the software cannot settle is the patch's
own name; the report asks the owner to pick one that names a room and
not the site.

**10. A fork does not inherit it.** `instance_settings` already stays
behind at the seamrip boundary ("the fork sets its own name, policy, and
icon"), and this key stays with it. The patch itself travels like any
other, members and all. Pointing newcomers at it is a statement by the
people who run a quilt about where that quilt talks about itself, and a
fork is by definition run by other people. An import also gives every
row a new id, so an inherited value would dangle.

## API

- `POST /api/v1/auth/signup` and `POST /api/v1/auth/invite` now leave a
  new account following the home patch, where one is set and offered.
  Their responses are unchanged; the row is in `GET /api/v1/me/nodes`.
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

- **Auto-membership at signup.** Decision 5 gives the reasons. A
  variant, memberships born hidden, fixes the profile listing and leaves
  the quorum, the tile and the notices as they are.
- **A card on Welcome with a button.** The first build. It asked a person
  who had just signed up to join something with nearly the same name,
  and the follow made it unnecessary.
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
- A follower cannot read the noticeboard, and on a patch that keeps its
  record closed sees "Proposals and decisions here are not public". The
  follow puts the patch in front of a newcomer; whether its page makes
  membership look worth a click is the patch's own settings and what its
  members post.
- A native client needs to do nothing for the follow, which is made on
  the server. One that draws its own empty-quilt offer applies decision 4
  itself; the release note says so.
