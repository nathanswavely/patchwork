# Credit is for adding, never for owning

Date: 2026-12-05. Status: **accepted**; implemented. Builds on
docs/adr/026 (community submissions), docs/adr/006 (a person owns what
their profile says they are in), docs/adr/039 (setup is the moment a
claimed patch goes live),
docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md
and docs/adr/2026-12-05-anyone-can-tell-the-owner.md.

## Context

A quilt starts empty and fills because people who know a town put its
venues, bands and collectives on it. That work is invisible today. The
person who suggested a patch hears that it was approved and then nothing:
not when its owner arrives, and no page anywhere says they did it.
`nodes.submitted_by` has recorded the fact since migration 015 and only
the review queue and the personal export read it.

The obvious ways to make contribution visible are the ones other
communities regret. Public edit counts gave Wikipedia a word for
optimizing the number instead of the work. Stack Overflow's reputation and
Reddit's karma breed farming. GitHub removed streaks, and a free t-shirt
turned Hacktoberfest into a spam flood. What has lasted elsewhere is
smaller: attribution, hearing that the work mattered, and being trusted
with less friction. OpenStreetMap and iNaturalist run on little else.

A listing is also about somebody. A patch page describes a venue whose
owner did not ask to be listed, and anything that rewards adding patches
rewards adding patches about people. So the reward must never look like a
stake in the thing added.

## Decision

**1. Credit says who added a patch and claims nothing else.** The person
in `nodes.submitted_by` is the patch's adder. An adder holds no role on
the patch, gains nothing when it is claimed, and is consulted about
nothing. The line a reader sees is "Submitted by Sam", never "Sam's".

**2. Credit is shown only when the adder asks for it.** One switch per
person, `users.credit_added_patches`, off by default, at Account settings
and offered on the suggestion form. Off is the default because
`submitted_by` has been private until now (a member seamrip already blanks
it) and because pointing at a venue is not always something a person
wants their name on. It is one switch and not one per patch: the question
is "do I want to be named for this kind of work", and a per-patch picker
is a chore nobody finishes. `GET|PATCH /api/v1/auth/me` carries it as
`credit_added_patches`.

**3. An unclaimed patch names its adder.** With the switch on,
`GET /api/v1/nodes/{slug}` carries `added_by` (`username`,
`display_name`, `avatar_url`) at the top of the payload beside
`is_unclaimed`, and the unclaimed line on the patch page reads "Unclaimed. Submitted
by" with a link to the profile; with no credit it reads "Unclaimed.
Submitted by the community." What a reader can do about it (claim it, or
send its owner the link) sits under that line as two quiet buttons. Omitted when the switch is off, when the
account is deleted or suspended, and when nobody is recorded.

**4. A profile lists what its person brought to the quilt.** With the
switch on, `GET /api/v1/users/{username}` carries `added_patches`, a list
of `{slug, name, status}` for every patch the person added that is
`unclaimed` or `active`, public, not removed and not hidden under
decision 6, oldest first. The profile shows it under "Brought to the
quilt". It is deliberately unpaged, like the rest of a profile.

**5. A list, never a number.** No surface shows how many patches a person
added, no page ranks people, nothing counts a streak and nothing is
awarded. A reader can count a list, and that is as close as the product
comes. This is the line that keeps the rest wholesome: a count next to a
name is a score whatever it is called.

**6. When the owner arrives, the page is theirs.** The moment setup
activates a claimed patch, the line leaves the patch page. The patch
stays in the adder's profile list, because that list is a statement about
the person. The owner may still take it out: `added_by_hidden` on
`PATCH /api/v1/nodes/{slug}`, stored in `nodes.added_by_hidden`, at Patch
Settings. A patch's admins read `added_by` and `added_by_hidden` on the
patch detail so the setting can say who it is about. Nobody is told when
an owner hides it, and `submitted_by` itself is never cleared: the record
stays true, only its display is the owner's to refuse. The field is
refused on an unclaimed patch: there is no owner yet, and the others who
may edit a listing must not be able to take a person's credit away.

**7. The adder hears that the owner came.** When setup activates a
claimed patch, the adder gets one notification, `submission.claimed`: the
patch they added has been claimed by the people who run it. It is sent
whatever the switch says, since it is private to them, and not sent when
the claimant is the adder or the adder's account is gone. This is the
reward that matters most and costs least: the listing did what it was for.

**8. The reviewer sees a record, and trust stays a person's decision.**
Each row of `GET /api/v1/admin/submissions` carries
`submitter_added_count`, how many patches by the same person are already
on the quilt, and `submitter_trusted`, whether they hold the quilt-wide
grant. The review queue says "4 patches they added are on the quilt" with
a link to the profile, where trust is granted. Nothing is granted at a
threshold. A number that unlocks a privilege is a number people farm, and
the admin reading four good listings is the check that four good listings
were made. This count is the one exception to decision 5, and it is shown
to instance admins only.

**9. Everything is derived when it is read.** Two columns, no table, no
counter, no worker. The profile list and the reviewer's count are queries
over `nodes.submitted_by`.

**10. Events are not credited yet.** An event's `created_by` is shared by
a member posting to their own calendar, a co-host and a stranger's
suggestion, and "added by" on a member's own event is noise. Crediting
suggested events needs its own decision about which of those count.

## Rejected alternatives

**Points, badges, leaderboards, streaks.** See the context. Each one
turns a favour into a competition and rewards volume, and volume on a
quilt is stale listings about people who did not ask for them.

**Credit on by default.** Makes public a fact that was private, for
everyone who already submitted, on the day it ships.

**Keeping "Submitted by" on a claimed patch.** The owner's page would carry a
stranger's name from its first day, and the natural reading of a name on
a page is that the person has something to do with running it.

**Dropping the patch from the adder's profile on claim.** It would make
the best outcome of a listing erase the credit for it.

**Automatic trust after N approvals.** See decision 8.

**Telling the adder when an owner hides the credit.** It turns a quiet
preference into an event between two people who have never spoken.

## Consequences

- An account deleted under docs/adr/086 loses the switch with the rest of
  its identity, so its credit disappears everywhere at once.
- Rejections stay where they were: said to the suggester, logged, shown
  on no page. Nothing here computes an approval rate.
- A duplicate suggestion earns no credit, since only one row becomes the
  patch. The reviewer's decline note is where "already here, thank you"
  is said.
- `users.credit_added_patches` and `nodes.added_by_hidden` travel in an
  admin seamrip with their rows. A member seamrip still blanks
  `submitted_by`, so a fork made by a member carries no credit.
- Neither field federates.
