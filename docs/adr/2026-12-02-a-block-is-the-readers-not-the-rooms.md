# A block is the reader's, not the room's

Date: 2026-12-02. Status: **accepted**; implemented (migration
`20261203T042306_blocked_people`). Narrowed on one surface by
docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md: on a
request for help, a block in either direction between the recipient and a
volunteer keeps that volunteer off the request, because what is released
there is a home address. Nobody is told why. Everywhere else a block still
changes only what the blocker reads. Argues against one line of
docs/adr/081 (decision 2, "no mute") and leaves the rest of it standing.
Relates to docs/adr/012 (leaving is a member right), docs/adr/049 (state
only what is enforced), docs/adr/083 (the contact card's audience),
docs/adr/086 (erasure) and docs/adr/093 (a notification follows an
obligation).

## Context

Nobody on Patchwork can block anybody. A patch admin can remove a person
from a patch (`memberships.status = 'banned'`), an instance admin can
suspend an account, and a reader can report a patch, an event, a person, a
proposal, a notice or a reply. A person who simply does not want to hear
from another person has two moves: leave the room, or ask an admin to
remove someone who may have broken no rule.

The question arrived from outside. The iOS app is going to the App Store,
and Guideline 1.2 asks apps with content people post for "the ability to
block abusive users from the service". It is still the right question. A
contact card (docs/adr/083) puts a phone number in front of every member of
a patch, and there is no way to take it back from one of them.

What one person can do to another here is narrower than on most platforms,
and the design follows from the list:

- There are no direct messages, no feed, no following a person, and no
  @mentions (docs/adr/081, decision 5).
- A person's words appear in three places: a notice, a reply under one, and
  a comment under a proposal. The first two are read only by the patch's
  admins and members. The third is a public read wherever the proposal is,
  and followers may write it unless the patch says otherwise
  (`comments.go`, docs/adr/050).
- Those words reach another person's bell in two ways: a reply or comment
  notifies the thread's participants with a 200-character excerpt, and a
  notice notifies the members when its author ticks Tell members.
- A patch admin can invite any username on the quilt. Declining deletes the
  row, so the same admin can ask again without limit.
- Federation carries none of it. Both inboxes accept Follow and Undo only,
  a person's outbox is empty, and an account belongs to one quilt.

Everything else a person does in a patch is an act rather than speech:
raising a proposal, standing, nominating, voting, attesting. Those acts are
the patch's record, and the electorate is one set (docs/adr/044).

Patchwork is built for local communities, and that settles what a block is
for. People in a patch are neighbours. In a hall a person can stop
listening to someone, and can walk out. What they cannot do is stay and
have the other person vanish. A platform that offers that is arranging
for people to share a room without meeting, which is a feed's job. The
maintainer's constraint on the noticeboard was "I don't want to build
something that turns into Facebook fights" (docs/adr/081), and it binds
here too.

docs/adr/081 refused "mute… a 'restricted' state for a person" as tools for
running a forum, so that whoever proposed one next would have to argue for
it. This is that argument. Every tool 081 lists is the room's: an admin
uses it and the room changes for everybody. A block changes one reader's
page and nobody else's. It gives admins no new power over a person and
creates no state a person can be put in. It is nearer to the reader's
switch that hides AI-reliant patches than to a ban.

## Decision

**1. A person can block another person, and it is the blocker's page that
changes.** One row: who blocked, whom, when. It is account-wide on the
quilt. A per-patch block would be the board-only mute 081 was right to
refuse, and the person is the same person in every room.

**2. A block hides speech and hides no act.** For the blocker, a notice, a
reply or a proposal comment by a blocked person is replaced by one line in
the same place, saying it is hidden and whom they blocked. The thread keeps
its shape: a hidden comment's replies keep their parent. Proposals,
candidacies and their statements, ballots, tallies, voter rosters,
attestations and the Record are untouched, for every viewer, always. Two
members of one patch must be able to see the same decision.

**3. Hidden means hidden until the block is lifted.** There is no control
to show one item. A block with a peek is a filter a reader tunes, and
tuning who one hears in a room is the feed this project does not build.
The server withholds the text, so the promise is enforced
(docs/adr/049) and the web and a native client cannot disagree. A member
may therefore vote without having read a blocked person's comment. That is
their choice, made when they blocked, and undone in one step.

**4. A blocked person's words do not ring the blocker's bell.** The
notifier drops four types when their actor is blocked by the recipient:
`proposal.comment`, `notice.reply`, `notice.posted`, and
`membership.invited`. There is no exception for an admin who pages the
members. Every other notification is delivered: a vote owed is an
obligation the member took on (docs/adr/093), whoever raised the question,
and a notice about a member's own standing is not the acting admin's
speech. An invitation from a blocked admin is still made and still
answerable from the invitee's own list. It only stops paging them.

**5. The way out of a room is the door.** A block does not make a shared
patch workable, and nothing is built to help it try: no list of the
patches two people share, no exception for patch business, no partial
view. A member who has blocked someone the patch runs through has a
patch they no longer take part in, and leaving is theirs by right
(docs/adr/012). The block says this in a sentence where it is made.

**6. A blocked person is not shown the blocker's contact card.** The
members room and the profile omit the blocker's shared items for that one
viewer. This is the single place a block changes what the blocked person
sees, and it is indistinguishable from the owner unsharing the item
(docs/adr/083), which they may do at any time anyway.

**7. Nothing else about the blocked person's view changes, and they are not
told.** They can read and write in every room they are in. Refusing their
reply, their invitation or their nomination would announce the block in
the error, and hiding the blocker's words from them would give two members
two versions of a room. A person who should not be in a room is removed
from it by its admins, through the door that exists. The block sheet offers
the report that asks for that, off by default.

**8. A block does not hide what is public.** A profile, a patch and an
event are public reads. A page a signed-out browser can load is not one a
block can take away, and the interface does not pretend otherwise.

**9. An admin's duty reads everything.** A patch's report queue quotes the
reported notice, reply or comment to its admins whoever wrote it. An admin
who has blocked a member sees the placeholder on the board like anyone
else, and the full text in the queue, because the queue is the job.

**10. A block is private to the person who made it.** No patch admin and
no instance admin surface lists blocks, and making or lifting one writes no
audit-log line, because instance admins read that log. The operator of the
database can read the table, as with everything else, and the privacy
policy says that in one sentence. The list is in the blocker's own data
export. Deleting an account erases the rows it appears in on either side
(docs/adr/086). Blocks stay behind in a seamrip: they are a person's
private preference about another account on this instance, not community
data (docs/adr/002).

**11. The block list is the reader's to see and undo.** Settings lists the
people blocked, each with Unblock. Unblocking restores everything at once,
because nothing was ever removed.

**12. The word is the verb.** CONTEXT.md's **Block** is a quilt pattern and
stays one. The interface says "Block" as a verb beside a person's name and
"Blocked people" for the list. Tables, routes and files say `blocked`.

## Consequences

- One migration: `blocked_people (blocker_id, blocked_id, created_at)`,
  keyed on the pair. The deletion boundary erases the rows, since a deleted
  account's `users` row stays as a tombstone (docs/adr/086).
- Three routes: `GET /api/v1/users/me/blocked`,
  `PUT /api/v1/users/me/blocked/{userId}`,
  `DELETE /api/v1/users/me/blocked/{userId}`. Blocking yourself is refused;
  blocking twice is a no-op.
- Notices, replies and comments gain `hidden_by_block` for a signed-in
  viewer, and carry no title or body when it is true. An anonymous read of
  a proposal's comments is unchanged. A notification already delivered
  before a block was made is left as it is.
- `Notifier.Notify` gains one check beside the one that already drops the
  actor. The four types are named in a list, so adding a notification type
  is a decision about that list and never a default.
- `GET /api/v1/users/{username}` gains `blocked_by_viewer`. It already
  varies by caller (docs/adr/083).
- The web grows a Block control beside Report on a person, a notice, a
  reply and a comment, a placeholder row in the noticeboard and the comment
  thread, and a Blocked people page in Settings. The iOS app follows.
- The release notes' client section records the routes and the fields as
  additive.
- A blocked person can still reply under the blocker's notice, in front of
  the room. That is accepted. The author can switch replies off, and the
  room's admins can remove the reply or the person.
- A member who blocks their patch's admin stops hearing that admin's pages
  to the members. That is accepted, and decision 5 is the answer.

## Considered options

**A block kept on the device.** The fastest thing an app could ship, and
the first feature the app would have that the platform does not. The server
would go on sending the blocked person's words to the bell. Rejected.

**A two-way block.** Each stops seeing the other, and the server refuses
the blocked person's replies, invitations and nominations. Rejected: it
splits a patch's shared record in two, every refusal is a notice of the
block, and it promises an invisibility a public page cannot keep.

**A fold with a control to show the item.** The first recommendation, on
the argument that a member should be able to read an argument before
voting on it. Overruled: see decision 3.

**Removing blocked speech with no placeholder.** Rejected because proposal
comments are threaded and a removed parent orphans its replies, the reason
docs/adr/081 kept the noticeboard flat.

**Letting "Tell members" through from a blocked person**, since a page to
the members is patch business. Rejected: it is the exception that turns a
block into a set of rules about which of a person's words count, and
decision 5 already says what to do when a patch's business comes from
someone a member will not hear.

**Refusing an invitation from a blocked admin.** Rejected. The error would
tell the admin they are blocked, and an invitation is the patch's act as
much as the admin's. Silence does the work.

**Reporting automatically on every block.** Rejected. It would hand admins
the list decision 10 keeps from them. The report is offered, not assumed.

**Letting patch admins see who has blocked whom**, as a signal of trouble.
Rejected for the same reason, and because a block is not an accusation.
