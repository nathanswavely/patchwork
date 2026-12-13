# A reject under consensus says why

**Status:** accepted, 2026-12-06. Applies docs/adr/047 (a vote is judged by
the rules in force when it opened) to a new rule about casting; builds on
docs/adr/044 (a vote is a fact, and proposals are public deliberation).

## Context

On a proposal judged by consensus, one reject defeats it however many
approve. The `formal` template sets that threshold for every proposal, and
any patch may set it for amendments. It is the strongest single act a member
has: one person, one click, and a decision the rest of the room wanted does
not happen.

That click owed nobody a word. The voters list showed a name beside
"reject", and what the person objected to was left for the room to guess, or
to ask in a discussion the voter was free to ignore. A block with no stated
reason cannot be answered. The author cannot revise toward it, the room
cannot weigh it, and the next proposal on the same question starts blind.

Loomio, compared with Patchwork in December 2026, requires a reason for a
block by default. The practice is older than either tool: in consent-based
decision making an objection is only an objection if it names a harm.

## Decision

### 1. Where one reject defeats a proposal, a reject carries a reason

A reject cast on a proposal whose threshold is `consensus` must come with a
reason of 1 to 2000 characters. Approve and abstain never need one, and
neither does a reject under `majority` or `supermajority`, where one vote
does not decide alone.

It is not offered as a patch setting. A patch that chooses consensus has
chosen that one person can stop a decision, and the reason is the cost of
that power, not an option beside it.

It does not apply to an election, which has no reject, or to an advisory
vote on an `admin` patch, where a reject decides nothing.

**It does not apply to a removal.** On a consensus patch one reject keeps a
member from being removed or banned, so the person rejecting is usually
defending somebody. Requiring them to post a statement under their own name,
into the room that is removing that person, inside the 48 hours an interim
ban allows, would make protecting a member cost more than removing one. The
first draft required it and an independent review caught it. A signed
reason in the discussion would also name a voter while a removal vote is
still open, which is the one vote where that matters most.

The rule is stated before anybody acts on it: "A reject needs a reason" is a
row in the vote's terms on the proposal page, and the formal template's
charter says so for patches made from it from now on.

### 2. The reason is a comment

The reason is posted as an ordinary top-level comment in the proposal's
discussion, by the voter, and the ballot is linked to it
(`votes.comment_id`). The voters list offers "Reason" beside the reject, and
the comment wears "Reason for rejecting" for as long as the link holds.

A separate reason field on the ballot was considered and rejected. It would
be a new piece of public text written by a person, and every such surface
needs its own answers: who may report it, what a block hides, what a
moderator may do, what happens to it when its author's account is deleted.
Comments have all of those answers already. And a reason belongs where it
can be replied to.

The vote and the comment are written together or not at all.

A member whose membership is hidden is shown to outsiders as a hidden voter,
and for those readers neither the voters list nor the comment marks the
comment as that ballot's reason. The comment itself is theirs and is signed
like any comment they write on a public record; a reader who compares
timestamps can guess. Hiding a membership has never hidden what its holder
chooses to say in a public discussion, and a member who needs more than that
can reject where the record is closed or talk to the room another way.

### 3. The requirement is frozen with the vote

Whether a proposal's rejects need a reason is stamped into its frozen terms
when it is created (`reject_needs_reason` in `voting_terms`), from the same
threshold the tally will be judged by. A patch that later moves from
consensus to majority does not change a vote already open, and the reverse.

Proposals open when this ships carry no stamp and are not affected. That is
ADR 047 applied to casting: a member who opened a proposal under one set of
terms is not handed a different one halfway through.

The stamp is computed by the server. It is not read from a patch's rules,
and a rules amendment that tries to set it sets nothing.

### 4. Deleting the reason does not undo the reject

If the comment is deleted, by its author or by a patch admin moderating the
discussion, the reject stands and counts, with no reason beside it.

The alternative was the natural one, and it is wrong: a reject whose reason
has gone is not a reject. A patch admin may delete any comment on their
patch. If that also cancelled the ballot, an admin facing a block would have
a button for it.

A voter who withdraws their own reason has still blocked the proposal, and
the page tells them so when they delete it. The room sees the reject with no
reason beside it.

### 5. Changing your mind unlinks

Moving from reject to approve or abstain clears the link, and the comment
stays in the discussion as an ordinary comment. Rejecting again later needs
a new reason. Re-casting the same reject while its reason is still up needs
nothing.

## Considered and rejected

- **Requiring a reason for every reject.** Under majority a reject is one
  voice among several and does not need to justify itself to be counted.
  Asking for it there would make a no cost more than a yes.
- **A minimum length.** A threshold invites filler. One honest sentence is
  a reason.
- **Letting the author or an admin rule a reason invalid.** That is a veto
  over a veto, held by the people the block is aimed at.
- **A distinct "block" ballot beside reject.** On a consensus proposal
  reject already is the block. A fourth option would be two words for one
  act.

## Consequences

- One nullable column on `votes`, and one key in the frozen terms.
- `POST /api/v1/proposals/{id}/vote` accepts `reason`, and answers 400 to a
  reject without one where the proposal requires it. A client built before
  this cannot reject on such a proposal until it sends one. That is
  client-breaking for the `formal` template and for consensus amendments.
- The sticky vote bar is hidden on these proposals, as it already is where a
  ballot would close the vote: it cannot run the extra step.
- A seamrip carries the link. A vote whose comment fails to import is
  imported without it, never dropped: on a consensus proposal a missing
  reject would flip the fork's outcome.
- Not built: showing reasons on the Record, and asking for a reason when a
  maintainer declines.
