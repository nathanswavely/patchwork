# A decision says what happens next

**Status:** accepted, 2026-12-06. Builds on docs/adr/055 (the Record is
assembled, not written), applies the strike-not-delete rule of
docs/adr/2026-11-11-a-record-can-be-struck-through-and-names-who-stood-down.md
to a new kind of text, and follows docs/adr/115's direction on the instance
admin's reach.

## Context

A proposal of type `action` or `other` changes nothing in the system when it
carries. An amendment rewrites a charter and a nomination makes an admin, so
their effect is visible the moment they pass. An action ("move the meetup to
Sunday", "spend the float on a new PA") passes and then the software has
nothing more to say. The proposal page reads "Approved". The governance
Record lists a title and the word "carried". Who is doing it, by when, and
whether it happened are held wherever the group talks, which is usually a
chat nobody will be able to search in a year.

This came out of comparing Patchwork with Loomio in December 2026. Loomio
prompts for an *outcome* when a poll closes: what was decided, what happens
next, and an optional date to review it. It was the largest gap the
comparison found, and the one most likely to decide whether a small group
uses proposals at all. A vote whose result leads nowhere teaches a group to
decide somewhere else.

Two things had to hold for it to belong here.

**It must not be a way to rewrite a decision.** The week before, the legacy
`PATCH /api/v1/proposals/{id}` was closed because it let the text of a
question change under the votes cast on it with no record. An outcome that
could be edited in place would be the same hole one step later: the
community's account of what it agreed to do, quietly reworded by whoever
holds the pen.

**It must not put new text on the Record that the Record's own rule
forbids.** ADR 055 holds that the Record is assembled from what exists, that
it discloses nothing a linked page does not already show, and that "a stored
conclusion and a recomputed explanation must not be rendered as one
sentence".

## Decision

### 1. A settled proposal can carry outcome notes

An **outcome note** is a short piece of text (up to 2000 characters) attached
to a proposal after it settles, with an optional **review date**. A proposal
may carry up to twenty. They live in their own table, `proposal_outcomes`.

They are offered where `status` is `approved` or `rejected`, which covers a
vote that carried, one that failed, one that lapsed, a maintainer's approval
and a maintainer's decline. A lapse is worth a note as much as a pass: "we
did not reach quorum, we will raise it again in March" is what happens next.

They are **never kept on an election or a removal**. An election's outcome is
a council, and the page already names it. A removal's outcome is the system's
own act, and the proposal is the room's on every surface; a free-text field
there is a place to write about a person.

### 2. Append-only, struck not deleted

A note is never edited. A correction, or the news that the thing was done, is
a new note, and the page shows them oldest first. The first reads as what was
agreed and the later ones as updates.

A note can be **struck**, and the row always stays: the page says a note was
withdrawn, by whom and when. What striking does to the text depends on who
strikes.

- **Its author** may strike it while they are still an admin or member of the
  patch, and that blanks the text. They are taking their own words back.
  Somebody who has left or been put out cannot: the account of a decision
  should not be blanked by a person who is no longer part of it.
- **A patch admin** may strike somebody else's note, and that hides it without
  destroying it. The room can still open it and read what it said; nobody
  outside the room is sent the text.

The first draft let any admin blank any note. An independent review pointed
out what that was: an admin could strike the author's "we agreed the float
buys a PA" and add "the float buys a mixer", leaving a line that said
something changed and nothing that said what. That is the hole this record
opens by describing. An admin needs a way to take down a note that should not
be up, and does not need to be the only person who knows what it said.

Notifications carry no note text, for the same reason. A bell or an email
that quoted the note would keep its words after it was withdrawn, and email
cannot be recalled.

### 3. Who writes

The proposal's author, while still an active admin or member of the patch,
and any active admin of the patch. Not an instance admin holding no role
there (docs/adr/115): this is a community's account of its own decision.

The rule is the same on every template. A note decides nothing, so it does
not follow `decision_method`, and a test runs all four templates against it.

Who reads is exactly who can read the proposal (`canReadProposal`). A note's
author is necessarily a member, so to a reader outside the room an author who
has hidden their membership is named the way a hidden voter is.

A patch whose `proposal_venue` is `elsewhere` has no settled proposals to
hang a note on: its proposals stay open and what the meeting decided is an
attestation, which carries its own summary.

### 4. The Record shows the latest note, labelled as one

A `vote` or `direct` entry on the Record carries a `note`: a plain-text
excerpt of the latest note that has not been struck. It is read at the moment
the Record is assembled; nothing is stored on the Record's behalf.

This is inside ADR 055. The text is on the proposal page the entry links to,
behind the same gate, so nothing new is disclosed. And it is rendered on its
own line under the label "Latest note:", in a field of its own and not in
`summary`. "Carried" is the stored conclusion and the note is somebody's
account of what follows; an unlabelled sentence under the outcome word would
read as the Record's own gloss on it.

### 5. A review date rings once

On the review date the note's author gets one notification,
`proposal.review_due`. If they are no longer in the patch, or their account
is gone, it goes to the patch's admins instead, because a date the community
set should not be lost with one person. It is sent by the hourly sweep and
deduplicated in `notification_reminders_sent`, as vote reminders are.

The day is the patch's own, read in its timezone. And a date more than two
weeks past never rings. The dedupe table stays behind in a seamrip and an
import gives every row a new id, so without that bound a fork's first boot
would announce every review the old instance had ever held.

There is no task, no assignee, no status and no overdue state. The reminder
is a prompt to come back and add a note. A group that wants a task tracker
has better ones than this would ever be.

Adding a note sends `proposal.outcome` to the people who took part in the
proposal and can still read it.

### 6. It travels, and it stays

`proposal_outcomes` travels in a seamrip, under the same member-view rule as
the proposal it belongs to: a fork that carries a decision carries what the
community said it would do about it. On account deletion the notes are kept
and their author reads "Deleted account" (docs/adr/086). A person's own notes
are in their personal export.

Outcome notes do not federate. A remote follower hears that a proposal
resolved, as before.

### 7. One list of hourly sweeps

The review reminder is a fifth hourly sweep. The server's loop and
`cmd/sim` each listed the sweeps by hand, and the simulation had already
fallen two behind: it never lifted an ended ban or escalated a report, so a
simulated month could not show either. Both now call
`handler.RunHourlySweeps`, and a test fails if either goes back to calling a
sweep directly.

## Considered and rejected

- **An editable outcome with an "edited" mark.** Simpler to build and what
  Loomio does. Rejected for the reason in Context: the mark records that the
  text changed and not what it said.
- **A reason field on the proposal row.** One outcome, overwritten. It cannot
  hold "done" beside "agreed", which is the whole use.
- **Tasks with assignees and due dates.** A different product. It would also
  put a named person's obligation on a public Record.
- **Outcomes on removals, visible to the room.** The room already has the
  proposal's discussion for that.
- **Prompting the author with a notification when a proposal settles.** The
  result notification already goes to every member. The form on the settled
  page is the prompt.

## Consequences

- A new table, two routes, two notification types and one sweep.
- The Record gains free text written by a patch's own author or admins. It is
  reportable with the proposal it sits on, and an admin can strike it.
- `GET /api/v1/proposals/{id}` grows `outcomes` and `can_add_outcome`. A
  client that ignores them loses nothing.
- Not built: turning a review into a new proposal, an outcome on an
  attestation, and reminding anyone but the writer.
