# A sense check asks and decides nothing

**Status:** accepted, 2026-12-07. Builds the advisory poll docs/adr/053 named
and left unbuilt; an exception to docs/adr/048 (proposals are born voting)
that 048's own reasoning allows; follows docs/adr/092 in keeping advice and
decision apart.

## Context

Everything a member can raise in Patchwork is a decision. A proposal opens
for voting the moment it is created (ADR 048), on terms frozen at that
moment (ADR 047), and the window closing settles it. That is right for a
decision and wrong for the step before one.

Groups do not go from an idea to a vote. They ask first: is this roughly
right, what is wrong with it, is it worth writing up. On Patchwork the only
ways to ask were a notice, which collects replies and no shape, or a real
proposal, which commits the group to an outcome on the first draft. A
proposal that fails because it was premature also meets the anti-retry
breather. So groups asked somewhere else, and a group that asks in a chat
tends to decide there too.

ADR 053 saw this from the other side. When it took the ballot away from
patches that decide at meetings, it said an "explicitly advisory poll is a
separate feature" and listed it as not built. The maintainer's patch has had
its own version since ADR 092: an advisory vote that returns to the admin
with a tally. Voting patches had nothing.

Loomio, compared with Patchwork in December 2026, calls this a sense check
and its documentation is blunt that it is not approval. That warning is
there because the failure is common: a temperature reading with a majority
in it gets treated as a decision nobody took.

## Decision

### 1. A sense check is a question with three answers and no outcome

A **sense check** is raised like a proposal: a title, a description, a
window. Members answer one of:

- **Looks good**
- **Could be better**
- **Needs a rethink**

It has no quorum, no threshold, no frozen terms that judge it, and no
result. When its window closes it is closed. Nothing is approved, rejected,
applied, lapsed or recorded as decided.

The answers are deliberately not approve, reject and abstain. The same three
words on a page that decides nothing would read as a vote that did not
count, and "could be better" is the answer a draft most needs and a ballot
cannot give.

### 2. It is not a stage on the way to a vote

A sense check never becomes a proposal. ADR 048 removed the draft and
discussion states because a proposal's terms and clock are stamped when it
is created, and anything that promoted a row into voting later would stamp
them at the wrong moment, or not at all.

So a sense check that should go to a vote is **raised as a proposal**: a new
proposal, started from the sense check's text, born voting on that day's
terms like any other. Nothing links the two rows. The sense check stays what
it was, a question that was asked.

That makes this an exception to "born voting" that keeps the rule's reason:
there is still no state that leads into a vote.

### 3. On every patch, whatever its rules

A sense check decides nothing, so it follows no `decision_method`, no
`leadership_model` and no venue. Any member or admin who may raise a
proposal may raise one:

- on a voting patch, alongside proposals;
- on an `admin` patch, where a member's proposal waits on the maintainer and
  a member's sense check does not, because there is nothing to wait for;
- on a patch whose `proposal_venue` is `elsewhere`. ADR 053 removed the
  ballot there so that a tally could not be played against a meeting. A
  sense check is not a tally of a decision and cannot be attested, applied
  or cited as one.

Every active admin and member may answer, with no tenure wait. Tenure exists
to stop a vote being packed, and there is no vote. Followers do not answer:
answering is a member's act, and becoming a member is the step
(permission gates are ladder steps).

A test runs every template, both kinds of author and every role against
vote, decide, open-vote and apply, and requires each to be refused: nobody
decides a sense check, because there is nothing to decide.

### 4. Counts, never names

The page shows how many gave each answer and how many of the patch's members
have answered. It never shows who. A viewer sees their own answer and may
change it while the window is open.

An open roster is right for a ballot, where the community is entitled to
check a decision (ADR 044). Here there is no decision to check, and names
would turn "could be better" into a position somebody has to defend.

"Never who" is held at every door a patch or its members can reach:

- **No audit line is written for an answer.** The audit log is read by
  instance admins, and a line saying who answered and when, beside a count
  that had just moved, is the answer. Blocking a person writes no audit line
  for the same reason.
- **A member seamrip carries only the exporter's own answers.** A fork made
  from it shows the question with the counts short, which is the honest cost
  of not handing every member a list of who said what.
- **Answering is not governance activity.** It does not reset anyone's
  inactivity clock, and neither does raising one. If it did, an admin who had
  skipped every real vote could keep a seat with one anonymous click, and
  who survived the sweep would tell the room who had answered.

One place still holds the names: the database, and so an instance admin's
full export. That is the instance's own record and a deliberate file, not a
page anybody reads while a question is open.

**The count is of people still in the room.** An answer counts while its
giver is an admin or member of the patch, as a ballot does. "3 of 8 members
answered" is then always a true sentence, and an admin cannot add people,
have them answer, and remove them again leaving the answers behind.

### 5. What it must never be mistaken for

Every guard that keeps a decision honest is told a sense check is not one.

- It cannot be voted on, decided, applied or put to an advisory vote; each
  of those routes refuses it by name.
- No sweep resolves it. The hourly pass closes it when its window ends and
  does nothing else.
- It is not on the governance Record, which lists what was decided.
- It never federates. A remote follower is told about decisions.
- It sends no "you have not voted" reminders and counts toward nobody's
  outstanding votes.
- Its banner says, while open and after, that nothing is decided by it.

It does keep the parts of a proposal that are about talking: a discussion,
revisions with their history, reports, blocks, and outcome notes once it has
closed, since "here is what we heard and what we will propose" is exactly
what one is for.

**Revising a sense check clears its answers**, and tells the people who had
answered. A ballot survives a revision because the voter is notified and can
change it, and because clearing ballots would be a way to restart a vote
that was going badly. An answer has no force to protect, and keeping it
would let somebody collect nine "looks good" on one question and show them
under another.

Withdrawing one notifies no members. An ordinary withdrawal tells every
member, by email where that is on; raising and withdrawing a question should
not be a way to write to a whole patch. The one exception is the person who
asked: if somebody else takes their sense check back, they are told, and
told who. An admin who could make a member's question disappear without the
member hearing of it would have a quiet way to keep things from being asked.

Once its window has ended a sense check can only be closed. It cannot be
withdrawn or revised afterwards, even from a page left open past the end.

A person who deletes their account takes their answers with them. A count is
only ever of people still in the room, so the answer had already stopped
counting, and keeping the row would keep nothing but an opinion with a name
on it.

### 6. Stored on the proposal row, kept out of the ballot

A sense check is a `proposals` row with `sense_check = 1`, `state`
`sounding` while open and `sounded` once closed, so it inherits the read
gate, the discussion, revisions and every list a proposal appears in.
Answers live in their own table, `sense_answers`, the way election ballots
do, and never in `votes`: nothing that tallies, resolves or audits a vote
can pick one up by accident.

Its closed row carries `status = 'withdrawn'`, the only terminal status the
schema has that is neither a yes nor a no. `state` says what it is. That is
the precedent a lapse set (docs/adr/097).

## Considered and rejected

- **Reusing approve, reject and abstain with new labels.** No new table, and
  every tally in the codebase would have to learn that these three votes do
  not count.
- **A separate entity with its own pages.** Clean, and a second copy of the
  read gate, the discussion, reports, blocks, the seamrip rules and the
  lists, each free to drift from the first.
- **Showing who answered.** See 4.
- **Letting a passing sense check open a vote automatically.** That is a
  decision by another name, on terms nobody froze.
- **More poll types** (ranked, scored, dot votes). A sense check exists to
  get a group to a proposal. Those exist to replace one.
- **Calling it a poll.** CONTEXT.md already rules the word out: a poll is
  what people call a vote that does not count, and this is not a vote.

## Consequences

- One column on `proposals`, one new table that travels in a seamrip and is
  kept on account deletion, one route to answer, two notification types.
- Every place that treats an open proposal as an open vote had to be checked
  and told otherwise. The matrix and the guards' tests are where a future
  change that forgets will fail.
- Not built: a sense check on a specific charter passage, and a sense check
  raised by a follower.
