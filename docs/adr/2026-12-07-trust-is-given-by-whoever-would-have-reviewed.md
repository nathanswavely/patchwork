# ADR: Trust is given by whoever would have reviewed

Date: 2026-12-07. Status: accepted. Amends the trust-scope record
(docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md:
the per-patch grant gains a second granter, "worth nothing on active
patches" stops being true, and decision 7's ask gains a page and a way to
be withdrawn), applies decision 10 of the repeating-events record
(docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md)
without changing it, and keeps docs/adr/026, 044 and 115 as they stand.

## Context

A patch with a busy calendar and few admins gets help from people outside
it: the person who books the room on Thursdays, a neighbour who posts every
show in town. Today that help has one shape on an active patch. Each event
is a suggestion, each suggestion waits for a patch admin, and none of them
may repeat, because a suggestion is one date.

The trusted-contributor grant waives exactly this cost, and only on
unclaimed patches. The glossary says so in two places: the grant is "worth
nothing on active patches", and "active patches are never askable". The
reason given is sound. Review is owed to whoever owns the calendar, and an
instance admin's grant waives only the instance admin's own queue.

That reason does not say a patch may never waive its own queue. It says the
instance may not waive it for them.

Three other answers were weighed and set aside:

- **"Become a member."** On an open patch this is the right answer and the
  cheap one, and decision 6 offers it. Elsewhere it is not the same thing.
  A member votes (docs/adr/044: the electorate is the members and admins),
  reads the noticeboard and the members-only shelf, and counts toward
  threads. A coalition that wants its calendar kept does not thereby want
  another voter, and nobody joins a band to post its gigs.
- **Letting the instance grant reach active patches.** The quilt-wide flag
  would then let an instance admin put a person on a calendar that has
  owners. That is the reach docs/adr/115 is removing.
- **A non-voting member tier.** Every gate that asks "is this person a
  member" would have to answer for the new tier. The grant below touches
  the calendar gates and nothing else.

Patchwork already delegates an act without granting standing. A co-host
holding `can_edit` edits an event on a patch they are not in
(docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md).

## Decision

**1. Trust is given by whoever would otherwise review.** On an unclaimed
patch that is an instance admin, as now. On an active patch it is that
patch's admins. One word, one rule: a trusted contributor is a person the
calendar's reviewer has said need not be reviewed.

**2. On an active patch the grant opens three things, for the holder's own
events only:** posting an event directly, making it repeat, and editing or
ending the events and series they made. `seriesEditable` and
`eventDirectEditor` each gain one clause, the creator who holds the patch's
grant. This is decision 10 of the repeating-events record applied, since the
holder now has standing the patch gave.

It is narrower than the grant on an unclaimed patch on purpose. There the
holder also attaches feeds, uploads CSVs and stands in the link handshake,
because nobody else exists to do it. Here the patch has admins, and those
three stay theirs. The holder never edits anyone else's event.

An event or a series the patch's admins later move inside the room is not
read or changed on the grant until it is public again, the way a co-host's
rights pause on a narrowed event. The edit answers with the whole stored
event, so a door that let the holder write would also let them read.

**3. Events posted under the grant are always public.** The rule that
governs a suggestion governs this: a person outside the room does not place
an event inside a patch's private calendar. A tier other than public is
refused, not rewritten, and the form does not offer one. Once posted it is
simply the patch's event, as an approved suggestion already is.

**4. The quilt-wide flag is never read on an active patch.** Only a row the
patch's own admins wrote counts there. `node_trusted_contributors.source`
gains the value `patch`, and `granted_by` is the patch admin. The claim
transaction keeps deleting every instance-granted row, so the rows on an
active patch are patch-granted by construction, and the gate asks for
`source = 'patch'` anyway so the rule is stated where it is enforced
(`userTrustedByPatch`). A test walks the active-patch gates with a
quilt-wide trusted contributor, and with a stale instance-granted row, and
requires the answer a stranger gets. An instance admin's revoke
(`DELETE /api/v1/admin/users/{id}/trusted-patches/{nodeId}`) does not touch
a row a patch gave.

The signed-in user's own payload lists the two apart: `trusted_patches` is
still the unclaimed patches a person may speak for, and `patch_trusted_on`
is the active patches that gave the grant. A client that read them as one
would offer the wider reach on the narrower grant.

**5. Granting is an admin act on every patch, whatever its decision
method.** Reviewing a suggestion is an admin act everywhere, and this
delegates that act and no other. Any admin of the patch gives it and any
admin takes it back. An instance admin holding no role there does neither
(docs/adr/115), and one who holds a patch's grant is that patch's trusted
contributor and acts as one: the public-only rule makes no exception for
the instance role. Both acts are audited (`node.trust_granted`,
`node.trust_revoked`) with the granter named. The holder is told when it is
given. Taking it back tells nobody: the form says "will be reviewed" again,
which is the truth.

**6. It is offered where the review cost is paid, and membership is offered
beside it.** Approving a suggestion on an active patch may carry
`grant_trust: true`, and the answer says what became of it in `trust`
(`granted`, `already_trusted`, `already_member`): a suggester who joined
while their event waited is approved all the same. The patch's queue states
each suggester's `submitter_standing`, and the review card shows the offer
only on `none`, as an unchecked line under Approve, naming the person. It is unchecked because approving one event is
a judgement about the event, and the listing approval's checked default
rests on a different fact, that the suggester brought the place. Beside it
sits "Invite to join", which is the existing invitation
(`POST /api/v1/nodes/{slug}/invitations`) and nothing new. An admin
delegating the calendar is the moment to be shown that a say in the patch
is also theirs to offer, and an invitation is something the person accepts.

On the suggest form, a non-member of an active patch is told what would
spare them the review, by the patch's own policy:

| `membership_policy` | Line under "It will be reviewed before it appears." |
|---|---|
| `open` | Members post events directly, with a Join control. |
| `approval_required` | Members post events directly, with an Ask to join control. |
| `invite_only` | Nothing. |

Both controls are the existing join, in the existing sheet, opened over the
form so a half-written event is kept. When it lands the form is a member's
form.

**7. A membership replaces the grant.** When the holder becomes an active
member or admin, the row is deleted in that transaction: one fact says what
a person may do on a calendar, and for a member it is the membership. A ban
deletes it too, since a ban closes every door. Leaving the membership later
leaves an ordinary suggester.

**8. The grant is not standing.** It adds no vote, no entry in the member
list or `member_count`, no thread, and no reading of anything the room
keeps. It is shown to the patch's admins, who see the list and revoke from
Patch Settings, and to the holder. `GET /api/v1/nodes/{slug}` already
answers `viewer_trusted`; it answers true on an active patch for a holder.

**9. Revoking leaves the calendar alone.** The events and series stay,
because they are the patch's. A series keeps making its dates and the
patch's admins change or end it, as they can any series.

**10. A patch that has moved still takes its trusted contributors'
events.** docs/adr/090 declines outsiders' submissions on a moved patch and
keeps every act its members had. The grant is something the patch gave, so
it sits on the members' side of that line.

**11. The ask has a page per patch.** The trust-scope record put the ask in
one place, the event form at the moment an event is about to queue, and gave
it no other door: "nobody should go looking for a rank". The second half
holds. The first cost more than it bought. The ask could not be linked to,
had one line in which to say what it opens, and was invisible to anyone who
had not started an event.

Each patch gets a page that answers one question, how to add this patch's
events without review, by the state the patch and the reader are in:

| Patch | Reader | The page |
|---|---|---|
| unclaimed | nothing asked | what a trusted contributor may do here, and the ask with this patch picked |
| unclaimed | a request waiting | says so, names the patches it covers, and offers Withdraw request (decision 12); if it does not name this patch, says this one can be asked about once it is answered |
| unclaimed | declined, in the cooldown | the date they may ask again |
| unclaimed | the grant reaches it | says so, with Add an event |
| unclaimed | signed out | the same explanation, with Sign in to ask |
| active, `open` | not a member | members post directly, with Join |
| active, `approval_required` | not a member | members post directly, with Ask to join |
| active, `invite_only` | not a member | members are invited; a suggestion is still welcome |

It is still not a rank to go looking for. It has no entry in navigation or
account settings, and it is about one patch's calendar. Every way in is from
a patch, so the page asks about that patch and offers no other: it has no
scope picker, and its form is the optional reason and the button. Naming
more patches or the whole quilt stays on the event form's panel, and an
instance admin may still answer wider than was asked.

The event form keeps its panel. A person halfway through an event must not
be sent to another page to ask, so the panel and the page are one component
used twice, and the line under the absent Repeats control opens the panel in
place.

Its address is `/patches/{slug}/contribute`, beside `/patches/{slug}/yours`.
The glossary avoids "contributor" alone as a word for a person; the address
is the verb.

The page is what other surfaces link to:

- the unclaimed patch page, as "I post its events" beside "It's mine" and
  "I know whose it is";
- a patch's events tab, as "Add events here often? Skip the review." under
  the toolbar, for a reader whose event would be reviewed;
- the event page, with the same line, for the person who made the event
  while their events are still reviewed. That is where
  `event.submission_approved` lands, the moment a person has just paid the
  review cost. The notification keeps its one link, to the event.

**12. A waiting request can be withdrawn.** A claim can be withdrawn and so
can a request to join. A trust request could only be made and read, which
went unnoticed while the ask was one line on a form and will not once a page
says "Your request is waiting".

`POST /api/v1/users/me/trust-request/withdraw` takes the caller's own
pending request and nothing else. It needs no id, because a person has one
open request. It follows the membership withdrawal
(`POST /api/v1/nodes/{slug}/withdraw`) point for point:

- The row is kept with `status = 'withdrawn'`, so the audit log can tell
  "changed their mind before anyone answered" from a decline and from
  `moot`, which is the request the world answered.
- It clears `message`, as withdrawing a join request clears `join_message`.
  The words were written for an ask that no longer stands.
- It tells nobody, and is audited as `trust.withdrawn` beside
  `trust.requested`.
- It starts no cooldown. The thirty days follow a decline, and nobody
  declined. The person may ask again at once.
- It claims the row with `UPDATE ... WHERE status = 'pending'`, the way an
  admin's answer does, so whichever of the two lands first stands and the
  other gets a 409.

A withdrawn request reads as nothing asked: the page and the form show the
open ask again.

One thing the membership withdrawal does and this does not: it does not
take the ask back off the admins' bells. A notification records the
membership a join request belongs to and nothing for a trust request, so
the bell stays, as it already does for a request another admin has
answered, and leads to a queue with nothing in it.

The button is on the waiting card, which names the patches the request
covers, since a request made from the form may name several and withdrawing
takes back all of it.

## Not decided here

**One open request per person.** With a page on every unclaimed patch, more
people will meet the limit while asking about a second patch. The page says
so plainly. Whether the limit should become one per patch is the same
question the next item has to answer.

**Asking a patch for it.** The existing trust request is one open ask per
person across the quilt, answered in Admin → Users. An ask a patch's admins
answer needs that limit to become per patch, a queue for patch admins, and a
bell. The offer in decision 6 does not depend on any of it, so it ships
first, and "active patches are never askable" stays true until this is
decided.

**Carrying the grant across a claim.** Instance-granted rows are deleted
when a patch is claimed. The new owner could be shown who kept the calendar
and asked whether to keep them. Worth doing; a separate decision.

**Handing a member part of the admin's work.** A member who reviews the
suggestion queue, attaches feeds or keeps the profile, without the rest of
the admin role. The help-requests record already has this shape (a
coordinator is a grant on one kind of help, held by a member). It is also
what the retired moderator role was, and where it would earn its place is
narrow: a maintainer patch can make another admin from the role dropdown,
and only meritocratic and elected patches cannot. No patch has asked.

**Reviewing members' public events.** On an open patch a person may join and
post in the patch's name at once. They may also vote at once, which is the
larger power, and the patch has `approval_required` and
`min_voting_tenure_days` for it. If a patch wants an open room and a kept
calendar, a posting tenure modelled on the voting one is the small answer.

## Consequences

- Schema: a migration that rebuilds `node_trusted_contributors` to widen the
  `source` CHECK (SQLite cannot alter one in place), and one that rebuilds
  `trust_requests` to add `withdrawn` to its `status` CHECK.
- Asking becomes repeatable. Until now one open request and the cooldown
  after a decline were the only brakes, and each ask rings every instance
  admin (`admin.trust_request`). With withdrawal a person could ask,
  withdraw and ask again, so `POST /api/v1/users/me/trust-request` takes a
  per-account rate limit: three up front and one back an hour, spent only
  by an ask that would ring the admins.
- The withdraw route joins `openToAnySignedInUser` in the route walk beside
  the other two withdrawals, for the same reason: it acts on the caller's
  own row and nothing else.
- The table still stays behind in a seamrip, `patch` rows included, and
  the stays-behind list says why: nothing on a calendar depends on the
  grant the way dueness depends on `seats`, what it let somebody post
  travels as events, and the fork's patch admins give it again from the
  same review card.
- Routes: `GET|POST /api/v1/nodes/{slug}/trusted-contributors` and
  `DELETE .../{userId}`, each with a row in the route walk, and
  `grant_trust` on `PATCH /api/v1/events/{id}/review`, refused on an
  unclaimed patch, where the grant is the instance admin's to give.
- CONTEXT.md: the **Trusted contributor** entry is rewritten around
  decision 1. **Trust request** loses "made from the one place the review
  cost is being paid" to decision 11, gains the withdrawal, and keeps its
  last sentence, that active patches are never askable, until the ask is
  decided.
- A notification type, `trust.granted`, to the person an active patch's
  admins gave the grant.
- A new SPA route for the page and a `weblink` path for the notification
  that links to it. The page reads what already exists
  (`GET /api/v1/nodes/{slug}`, and `GET /api/v1/users/me/trust-request`,
  whose `nodes` already names the patches a request asked about, which is
  how the page tells "waiting on this one" from "waiting on others"). No
  new endpoint.
- The event form's `postsDirectly` and `canRepeat`, and the shared
  `eventPostingRight`, read `viewer_trusted` on an active patch as they
  already do on an unclaimed one.
- Release notes: every item above is a change to what `/api/v1` accepts or
  returns. None refuses or misleads an existing client.
