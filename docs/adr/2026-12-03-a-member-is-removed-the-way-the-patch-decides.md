# A member is removed the way the patch decides

**Status:** accepted, 2026-12-03. Applies docs/adr/051 and docs/adr/100's
rule (a control may not outrank the mechanism the patch advertises) to
removal; applies docs/adr/092 on `admin` patches and docs/adr/047's frozen
terms to the vote; narrows the instance admin's reach set by the original
`UpdateMember`.

## Context

Found in use, on a small patch: its admin opened Patch Settings → Members,
pressed Remove beside a member, and the member was gone. No vote, no
review, no record on the governance page. The patch decides by majority.

As built, `PATCH /api/v1/nodes/{slug}/members/{userId}` with
`{"status":"banned"}` was the whole of removal, and its gate
(`internal/handler/memberships.go`, `UpdateMember`) was "an active admin of
this patch, or any instance admin". It ran the same on every template. So:

- **The patch's own documents said otherwise.** Formal's conflict
  resolution lets an admin remove someone only in an emergency, has the
  council review it within 48 hours, and requires a council vote,
  appealable to the members, for a permanent removal. Formal's bylaws §2.3
  remove a council member by member proposal. Collaborative's conflict
  resolution lets anyone who disagrees with an admin's ruling take it to a
  community vote. Casual said nothing about removal at all, so its members
  had no way to know an admin could do it alone. None of that existed in
  code. The page recited a mechanic the patch did not run, which is
  docs/adr/041's failure and the one 051 and 100 closed for promotion.
- **One admin could remove another.** The only floor was the last admin.
  On an elected patch that bypassed §2.3 outright, and nothing in
  `UpdateMember` cleared `seats.holder_id`, so the removed councillor went
  on holding the chair: `vacantSeat` never found it and no nomination could
  fill it. Demotion through the role dropdown, and an admin leaving, had
  the same seat bug. Only account deletion, election resolution and the
  inactivity sweep ever freed a chair.
- **Remove was a ban.** The button set `status = 'banned'`, which blocks
  rejoining, following, requesting and invitations until an admin lifts
  it. There was no way to end somebody's membership without also shutting
  every door, and no way to ban for a period. The notification said "You
  have been removed", so the person was not told they were banned.
- **An instance admin with no role in the patch could remove its
  members.** Everywhere else in the room (the noticeboard, docs/adr/081)
  an instance admin holding no role there is an outsider.

## Decision

### 1. Removing and banning are two acts

- **Remove** ends a membership: the row goes to `status = 'left'`, as if
  they had left. They may come back through the patch's ordinary door. On
  an open patch that means rejoining at once; on an approval patch it
  means asking, and the admins may decline; on an invite-only patch it
  means being invited. There is no waiting period.
- **Ban** removes and also closes every door: joining, following,
  requesting and invitations are refused until the ban lifts.

They are different claims. A removal says "you are not a member now". A
ban says "you may not be here". A community voting out somebody who
stopped keeping their commitments has not called them a danger, and a ban
is the only act that stops someone *following*, which anyone may otherwise
do on any public patch. Each has its own notification
(`membership.removed`, `membership.banned`), so neither tells a person the
other happened.

On an open patch a removal does not keep anyone out, and the Members page
says so: a patch that needs it to stick bans.

**A ban may end** (`memberships.banned_until`, NULL for no end). The
hourly sweep (`LiftEndedBans`) lifts an ended ban to `left`, not back to
what it was: the person comes back through the door like anyone else,
because putting them back would make them a member again without asking
them, the consent asymmetry docs/adr/117 runs on. "Removal for a defined
period", which the Collaborative and Formal documents promise, is now
something the code does instead of something an admin has to remember.

**A follower can only be banned.** Removing a follower is meaningless,
since they can follow again a second later.

### 2. Who decides follows `decision_method`

| The patch decides by | Removing or banning a member or admin |
|---|---|
| `admin` (Minimal) | The admin acts directly, on Patch Settings → Members. The maintainer decides everything there (docs/adr/092). |
| `majority`, `consensus` | A **removal proposal**. `UpdateMember` refuses the direct act with a 409 that names the mechanism. |
| `proposal_venue = 'elsewhere'` | The admin acts directly. The meeting decided it; Patchwork records the act in the audit log, as it does a rules change applied there. |

A removal proposal is a `membership` proposal with `target_user_id` and a
new `proposals.removal` column (`remove` or `ban`), plus `ban_days` for how
long a ban lasts once it takes effect. Not a new `proposal_type`: that
column's CHECK cannot change without rebuilding a table others hold foreign
keys into, the reason migration 050 gave for elections. `ratifyNomination`
refuses anything carrying `removal`, so carrying a removal can never
promote the person it removes.

It is decided by the patch's **ordinary threshold**, the one its other
proposals use, frozen at creation (docs/adr/047). Carried, it applies
itself with no admin step, as a ratified nomination does. Any member may
propose one, as Formal's bylaws say of a councillor. It is refused against
yourself (leave instead), a follower, the patch's only admin, or somebody
who already has a removal vote open.

**Banning a follower stays an admin's direct act on every template.** A
follower is not in the room, holds no vote, and a ban on watching is a
safety tool rather than a membership decision.

**The person named does not vote on their own removal.** The proposal's
frozen terms carry `subject_recusal: true`, so the vote gate, the quorum
denominator and the "waiting on your vote" nudge all leave them out from
the one place each already reads. On a consensus patch, where one rejection
fails a proposal, it is what stops them vetoing it. `recusedSubject`'s
floor still holds: recusal never empties an electorate.

### 3. An admin can act at once, and the vote follows

On a voting patch an admin may open a removal proposal with an **interim
ban** (`interim_ban`). The person is banned in the same request that opens
the vote, and the vote runs for **48 hours** whatever the patch's usual
window, because somebody is out of the room while it runs. Formal's text
already said the council reviews an emergency removal within 48 hours;
this is that review, held by the members.

- **Carried:** the proposal's outcome replaces the interim ban (a removal,
  or a ban for its days).
- **Rejected, lapsed, or withdrawn:** the interim ban lifts and the
  person's standing comes back exactly as it was, role and seat included.
  A vote that does not carry never keeps anybody out, the counterpart of
  holdover's "no clock ever removes anybody". Restoring here asks nothing
  of them, because they never chose to leave.
- **An admin lifting it** from the Banned list puts them back the same way.
  The vote keeps running.

The interim ban keeps the person's role and seat on their row, so that a
failed vote can restore them; their seat is freed only if the removal
carries. It is not called a suspension: `users.suspended_at` is the
instance admin's quilt-wide account suspension, and the two must not share
a word.

This keeps the lining enforceable. A harasser is out of the room the
moment an admin acts; what the community gets is the final say, not a
delay.

### 4. Ending an admin's role frees their seat

Removal, a ban, a demotion through the role dropdown, and an admin leaving
all clear their `seats.holder_id` (`vacateSeatsOf`), audited
`seat.vacated` with a reason. The last-admin floor stays at every door,
including at the moment a carried removal applies, so two removals
carrying together cannot leave a patch nobody can administer.

### 5. Instance admins act on people quilt-wide, not inside a patch

`UpdateMember` no longer lets an instance admin with no role in the patch
remove or ban there. They have account suspension for a person, and the
instance's report actions for a patch that shelters one, as the lining
describes. The empty-council repair in `UpdateMember` is untouched: it is a
door back into a patch's own mechanisms, not a way around them. Approving
and rejecting join requests keep their existing gate.

### 6. A removal proposal is the room's

Even on a patch whose governance record is public, a removal proposal, its
discussion, its revisions and its reactions are readable only by the
room (active admins and members, and instance admins, as for a closed
record) and the person it names, who can read it from outside the room an
interim ban put them in (`canReadProposal`). Outside the room it is not
listed, not counted in the overview, not on the Record, not in the
activity feed, and not carried by a member seamrip from a patch the member
is not in. It never federates: not its Create, not its votes, not its
resolution, and not by a pull of `/ap/proposals/{id}`. A follower may
comment on a patch's proposals; not on this one.

Putting the read gate on `/ap/proposals/{id}` and on
`GET /api/v1/proposals/{id}/revisions` closed two older holes on the way:
neither asked whether a patch's record was public at all, so both served a
closed record's proposals to anyone holding an id.

## Consequences

- `PATCH .../members/{userId}` takes `status: "removed"` as well as
  `"banned"`, and `banned_until` with a ban. The banned listing
  (`?status=banned`) returns every role, `banned_until`, and
  `interim_proposal_id` for somebody held out by a running vote.
- `POST /api/v1/nodes/{slug}/proposals` takes `removal`, `ban_days` and
  `interim_ban`; `GET /api/v1/proposals/{id}` returns `removal` (`kind`,
  `ban_days`, `interim_ban`) and the list returns `removal` per row.
- Migration `20261203T145609_member_removal.sql` adds
  `memberships.banned_until` and `proposals.removal`, `ban_days`,
  `interim_ban`. All four travel in a seamrip; without `removal` an open
  removal vote would arrive on the fork as a nomination of the same person.
- The Members page sends a voting patch's admin to the proposal form
  (`?type=removal&user=<id>`), where "Ban them now while the members vote"
  is the interim ban. Elsewhere it offers Remove and Ban, a ban with an
  optional end date. The proposal form offers Removal to any member on a
  voting patch.
- The Casual, Collaborative and Formal documents now describe this. They
  are template text, so they reach new patches; an existing patch's
  documents change by amendment like any other. The lining does not
  change.
- Existing `banned` rows stay bans, with no end.

## Not done

- A removal decided at a meeting is an admin's direct act with an audit
  entry, not an attestation of its own. Leadership and amendment
  attestations exist; a third kind for membership was more than this
  needed.
- Removing a patch's only admin is refused rather than handed to the
  succession mechanics. A community that wants its sole admin gone has
  the seamrip, and the inactivity and interim-offer machinery for an
  admin who has gone quiet.
