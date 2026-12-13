# A public record can be followed, and a notice can become a proposal

**Status:** accepted, 2026-12-07. Applies docs/adr/081 (the noticeboard is
the room's) and the governance record's own setting; follows the event feeds
of docs/adr/2026-12-04-a-tag-and-the-quilt-keep-a-calendar.md.

## Context

Two small gaps came out of comparing Patchwork with Loomio in December 2026,
both about how a group gets to a proposal and how anyone hears of one.

**The noticeboard and proposals did not know about each other.** A group
talks a thing through where it talks: on Patchwork that is the noticeboard.
When the talk turns into "let's decide this", somebody had to open the
proposal form and type it again. Small as that is, it is the moment a group
decides to carry on in the chat it was already in.

**A public governance record could not be followed.** A patch may open its
record to everyone. A person who cares how a venue or a coalition decides,
and is not a member, could read the record by visiting it. Nothing told them
when it changed. Patches already publish their events as a feed; their
decisions had none. Loomio answers this with chat webhooks, which would be a
new outbound caller for every instance and a dependency on somebody else's
service.

## Decision

### 1. "Propose this" carries an id and nothing else

A notice offers "Propose this" to the person who wrote it. It opens the
proposal form with the notice's id in the address, and the form fetches the
notice through the noticeboard's own gate and fills in the title and text
for them to edit.

It is offered on your own notice only. Anybody in the room could always copy
a notice into a proposal by hand, and still can. But a button that takes
another member's members-only words and puts them on a record that may be
public, under your name, in one click and without telling them, is not a
convenience worth building.

- **The text is never in the address.** A notice is members-only, and an
  address ends up in history, logs and screenshots.
- **Nothing is stored.** No link from the proposal back to the notice. A
  notice is the room's and a proposal follows the patch's record setting,
  which may be public: a stored link would be a public pointer at a
  members-only page, and would say that a private conversation exists.
- **The author is told once**, on the form, that a proposal may be readable
  more widely than the notice it started from. Copying a members-only text
  into a public proposal is theirs to decide, with that in front of them.

### 2. A patch with a public record has a proposals feed

`GET /api/v1/nodes/{slug}/proposals.rss` exists where the patch is public,
active, and keeps a public governance record. Anywhere else it is a 404
indistinguishable from a patch that does not exist.

It carries exactly what a signed-out reader of that patch's proposals list
sees, and the test that holds it compares the two sets. So:

- **Never a removal.** A removal is the room's on every surface, a public
  record included.
- **Title, outcome and the proposal's own description**, as plain text. Never
  the proposed charter text, which may belong to a members-only document;
  never comments, ballots, counts, outcome notes or an author's name.

A title is the author's, and it is already on the public list. An amendment
titled "Update the operating agreement" names a document whose text is
members-only, and a nomination's title names a person. The feed adds nothing
there that the public record does not already show, but it is the first
surface built to be copied by other people's software, so the setting that
opens the record now says a feed comes with it, and that copies already
fetched stay fetched if the record is closed again.

**A proposal is two events.** "Proposed" when it is raised and, once it is no
longer open, its outcome, as a second item with its own identifier and the
time it settled. Most feed readers ignore a changed title on an item they
have seen, so a single item per proposal would announce that a thing was
proposed and never that it was decided, which is the half a follower wants.
A change an admin applies directly is one event.

The outcome is in the proposals list's own words: Approved, Applied,
Rejected, Declined, Not decided, Nobody elected, Withdrawn. A maintainer's
decline is never worded as a vote that failed (docs/adr/092), and the feed
states the stored outcome without recounting anything.

It is mounted outside the federation gate, like the event feeds: a feed
reader has no account and does not care whether the instance federates.

It is a feed and not a webhook. A feed is pulled by whoever wants it, makes
no outbound call, names no third party, and works with the reader a person
already has.

### 3. The form asks what happens if it passes

The description field's prompt now reads "What you are proposing, why, and
what happens if it passes." A proposal that says what follows is easier to
vote on and easier to write an outcome note for
(docs/adr/2026-12-06-a-decision-says-what-happens-next.md).

## Considered and rejected

- **A stored "started from" link, shown only to the room.** It would be
  accurate and occasionally useful. It is also one more per-viewer redaction
  to get right on every surface a proposal appears on, for a convenience.
- **Converting the notice**, so it becomes the proposal and leaves the
  noticeboard. The two have different readers.
- **Chat webhooks** (Slack, Discord, Matrix). An outbound caller, a secret to
  store per patch, and a place for a members-only text to leak to.
- **A quilt-wide proposals feed.** A person follows a community's decisions,
  not a city's worth of them.

## Consequences

- One new public route, read-only and cacheable.
- No new table and nothing new stored.
- Not built: a feed for a person's own patches behind a secret, the way My
  Quilt's calendar has one.
