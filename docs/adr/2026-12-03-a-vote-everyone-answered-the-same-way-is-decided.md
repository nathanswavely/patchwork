# A vote everyone answered the same way is decided

**Status:** accepted, 2026-12-03. Amends docs/adr/041's sole-voter early
close, which becomes the one-voter case of this rule.

## Context

A two-member patch put a time-sensitive rules change to a vote. Both members
approved it within the hour, and the page then said "3 days left". Every
eligible voter had voted and nobody had voted against, so the outcome was
certain unless somebody changed their mind, yet the change waited out the
whole window.

docs/adr/041 closed a vote early for an electorate of one, on the grounds
that "a deliberation window for an electorate of one protects nobody", and
left everything larger alone so that the window "still holds space to
reconsider". It also held that an abstain never closes early, reading one as
"not deciding yet".

Making votes final was considered and rejected. Changing a ballot is what
the window is for, and the shipped charters say so ("change your vote, at
any point before it closes"). If the first ballot were binding, careful
voters would hold theirs until the last day, the tally would say less about
where a vote was heading, and nobody could act on what the discussion
showed them. That costs every vote in order to shorten the rare unanimous
one.

## Decision

**A vote closes as soon as every eligible voter has a ballot in and the
ballots are not split between approve and reject.** The tally then decides it
exactly as the clock would have: quorum is met by definition, and the
threshold runs over the same counts.

The window holds space for two kinds of people: those who have not voted,
and a minority who might still win somebody over. With full turnout and no
split, neither is left. The only thing a running clock still protects is a
voter changing their own mind, and the page warns them before the ballot
that would close the vote. A split vote stays open even at full turnout,
because the minority might still persuade someone.

**An abstention is a ballot cast.** This reverses 041's reading. A person
who has not decided has not voted; one who abstained has. So two approvals
and an abstention close the vote and carry it, and a vote everyone abstained
on closes and fails, since nobody supported it. The one-voter case follows:
a sole voter's abstention now closes the vote too.

**Where it does not apply:** an advisory vote on an admin-decides patch
(docs/adr/092), where the voters are not who decides, and an election
(docs/adr/051), whose approval ballots over a slate have no "same way" to
agree on.

**It is applied everywhere, not as a rule a patch configures.** It is 041's
reasoning taken from one voter to many, and 041's close was never optional.
A patch that wanted the full window after everyone had voted the same way
would be keeping it open for nobody.

### Mechanics

- `unanimousTurnout` in `internal/handler/proposal_early_close.go` is the
  rule, written once and kept free of the database. The ballot path, the
  sweep and the page all ask it.
- The electorate is the vote's own: its frozen terms (docs/adr/047), less a
  recused subject (docs/adr/051), counted by the one set the gate admits
  (docs/adr/044). Agreement is read over every *counted* ballot, so a ballot
  that outlived its caster's place in the electorate still counts as a split.
- `VoteOnProposal` closes the vote on the ballot that completes it.
  `SweepProposals` also closes running votes that are already decided, which
  catches a vote completed by somebody leaving rather than by a ballot, and
  closes proposals that were unanimous before this shipped on the first sweep
  after it.
- `GET /api/v1/proposals/{id}` carries `closes_on_turnout` (whether the rule
  applies to this vote) and `closing_ballots` (which of the viewer's ballots
  would close it). The vote panel states the rule while there is more than one
  voter, and warns the viewer whose ballot would close the vote. The sticky
  vote bar is hidden for that viewer, because it only appears once the panel,
  and the warning, have scrolled away.

## Consequences

- The shipped Casual, Collaborative and Cooperative charter texts say a vote
  closes early. Charters already adopted by existing patches are the patches'
  own text and are not rewritten. Where one says "open for 3 days" it is now
  an upper bound, and the vote panel states the rule where people vote.
- The last voter decides when the vote closes. If they agree with everyone
  else or abstain, the vote closes. Voting the other way splits it and it stays
  open. Leaving the ballot uncast keeps the window open without taking a side.
  The warning says so before the click.
- A vote someone cast and then lost their place in the electorate for can
  still block an early close by disagreeing. Under 041's terms that ballot
  counted anyway, and counting it for the tally but not for agreement would
  close a vote on a split.
