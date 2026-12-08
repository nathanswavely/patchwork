# A removal vote shows names after it closes

**Status:** accepted, 2026-12-07. Narrows docs/adr/044 ("a vote is a fact",
and the open roster that follows from it) for one kind of vote; builds on
docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md and
docs/adr/006.

## Context

Every vote in Patchwork is open. While a proposal is voting, anyone who can
read it sees the running count and, under "Show voters", who voted which
way. ADR 044 chose that on purpose: proposals are public deliberation, and
a ballot is a fact a community is entitled to check.

A removal is the one vote that is about a person. The 2026-12-03 record made
it the room's on every surface and recused the person it names. It said
nothing about ballots inside the room, so a removal ran with the same open
roster as a proposal to move a meeting.

Three things followed, found while comparing Patchwork with Loomio (which
offers results hidden until close) in December 2026.

- **Members voted in front of each other, on each other.** A member deciding
  whether to remove a friend of the admins could see, before choosing, how
  the admins had voted, and knew the admins would see theirs. In a group of
  eight that is not a secret ballot being withheld. It is a show of hands in
  a room where one of the hands might be next.
- **The person named could read the roster.** They are not in the electorate
  but they can read their own removal, and the page sent them every visible
  voter's name and ballot, live, including while an interim ban had them out
  of the patch. If the vote failed they came back knowing exactly who had
  tried to remove them.
- **The proposer was told each ballot.** `proposal.vote_received` goes to a
  proposal's author with the voter's name and the value. On a removal the
  author is the person who asked for it.

## Decision

### 1. While a removal is voting, nobody is sent names

On an open removal or ban proposal, the voters list carries one entry per
ballot with its value and no identity: no user id, no username, no display
name, and `withheld: true`. The count stays live. That holds for every
reader, the patch's admins included.

The list and the count never disagree: there is one entry for every ballot
the count includes. A ballot that no longer counts, because its voter has
left the patch since, is left out of the unnamed list. In a room of eight
everybody knows who voted and then left, and an entry marked "not counted"
would be that person's ballot with their name on it.

A viewer still sees their own ballot (`my_vote`).

### 2. When it settles, the room sees the roster

Once the proposal settles (carried, failed or lapsed), the roster is what it
is everywhere else: names and ballots, to the room. ADR 044 stands. A
removal is a decision a community made about one of its own, and who made it
is the record.

The room is the patch's active admins and members. An instance admin holding
no role there may read a removal (the 2026-12-03 record) and is sent the
count, not the roster (docs/adr/115).

**A withdrawn removal never shows names.** Withdrawing is not settling. If it
were, the rule above would have a door in it: whoever proposed a removal, or
any admin, could watch the count, withdraw, read every ballot, and file again
knowing who was defending the person. The first implementation had exactly
that door and an independent review found it.

For the same reason the person a removal is about cannot withdraw it, even
as an admin of the patch, and an instance admin with no role there cannot
withdraw one either.

### 3. The person named never sees individual ballots

Not while it is open and not afterwards. They see the outcome and the count,
as anyone in the room does. A member who survives a removal vote goes on
sharing a room with the people who voted, and the roster would be a list of
who to hold it against. The room keeps the record; the subject does not get
the list.

This is the one place a member of the room is sent less than the room. It is
keyed on the proposal's `target_user_id`, so it follows the person and not a
role.

### 4. The other doors

- **`proposal.vote_received`** is not sent for a ballot on a removal. The
  author sees the count move on the page like everyone else.
- **A member seamrip** leaves out the votes of a removal that is open or
  withdrawn. The proposal travels; its ballots travel once it has settled.
  And a removal about the person exporting is left out of their export
  altogether, with its discussion. Carrying it with the ballots stripped
  would hand a fork a vote that reads as though nobody cast one.
- **The audit log** records that a ballot was cast on a removal and not which
  way. It used to record the value, and the audit log is read live by
  instance admins, who on a small quilt are often that patch's admins too.
  One admin reading ballots their co-admins cannot see is worse than the open
  roster this record replaces.
- **ActivityPub** already carries nothing about a removal.
- **A hidden member** is shown as a hidden voter to anyone outside the room,
  as before. This record changes nothing about that.

### 5. What this does not hide

- **The count.** Live counts are how a member knows a vote is real and where
  it stands. On a tiny electorate a count can imply a ballot (two votes, two
  rejects, and you know who the two voters must be). That is inherent in
  counting anything in a group that small, and hiding the count until close
  would also hide whether quorum is in reach.
- **That somebody voted.** The audit log still names who cast a ballot, to
  instance admins, without the value.
- **The full export.** An instance admin's seamrip is the whole database,
  ballots included. It is a file made deliberately, not a page read while a
  vote runs.

## Considered and rejected

- **Secret ballots everywhere.** Not asked for, and it would reverse ADR 044
  for votes where openness is the point.
- **A patch setting.** A patch does not get to opt its members out of this.
  A setting would also be one more rule to freeze, explain and get wrong.
- **Hiding names for good.** A removal nobody can attribute is a removal
  nobody can be held to account for. The pressure this record is about is
  pressure while choosing, and that ends at the close.
- **Hiding the count until close.** See above.
- **Elections.** The running count of an election is a separate question
  (`election_view.go` says so) and stays as it is.

## Consequences

- `GET /api/v1/proposals/{id}` may send voters with empty identity and
  `withheld: true`, and adds `voter_names` for this viewer, so a client can
  say why: `shown`, `after_close`, `withdrawn`, `room_only` or `never`.
- A reject under consensus needs no reason on a removal
  (docs/adr/2026-12-06-a-reject-under-consensus-says-why.md), so nothing in
  the discussion signs a ballot either.
- Not built: withholding the proposer's name, and a way for the subject to
  answer the proposal while banned.
