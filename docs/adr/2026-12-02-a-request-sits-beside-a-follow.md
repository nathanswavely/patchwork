# A request sits beside a follow

**Status:** accepted, 2026-12-02. Amends docs/adr/088's storage decision;
leaves its decisions 1 to 4 standing, and applies decision 1 more strictly
than 088 itself did.

## Context

Found in use, on the live build: a person following an approval-required
patch pressed Become a member, sent the request, and the Follow control was
gone. The page showed "Membership requested" and nothing else, which made it
look as if asking had followed them automatically. It had done the opposite.

`memberships` is `UNIQUE(user_id, node_id)`, one row per person per patch,
and a request was a state of that row: `role='member', status='pending'`.
A follow is `role='follower', status='active'` on the same row. So when a
follower asked, `JoinNode` overwrote the follow with the request. From that
moment:

- **They were not following while they waited.** My Quilt counts every
  active relationship, so the patch's events and notices dropped out of
  their feed at exactly the time they were waiting to hear from it. The
  patch's follower count went down by one.
- **A withdrawal or a rejection left them with nothing.** Both set the row
  to `status='left'`. Nothing put the follow back. Being turned down
  silently unfollowed them, and so did changing their mind. The only record
  of the follow was the audit row's `{"from":"follower"}`, which nothing
  reads.
- **They could not follow back.** A follow from a pending row was a 409,
  "membership request already pending". CLAUDE.md says anyone can follow
  any public patch regardless of membership policy, and this was the one
  person refused.

Nobody chose this. docs/adr/088 considered giving requests their own table
and kept them on the row, because a request then had one piece of state of
its own (`join_message`) and the unique constraint already bought "one open
request per person per patch". Whatever the row held before the request
never came up. And 088's own first decision, "a requester is outside the
ladder", made the outcome worse: a request is not a relationship, so a
follower who asked held no relationship at all.

The one-row model is right for standing. A person holds exactly one rung,
and a member does not need a follow row beside their membership because
membership covers everything following gives. The flaw is narrower: a
request is not a rung, and it was stored in the rung's place.

## Decision

**A request sits beside the person's standing instead of replacing it.**

- **`memberships.requested_at` marks an open request.** On a follower's row
  the standing stays (`role='follower', status='active'`) and
  `requested_at` carries the request, with `join_message` beside it as
  before. A request from somebody with no standing is still
  `status='pending'`, as 088 has it, and gets `requested_at` too, so "when
  did they ask" is one column. The migration fills it from `joined_at` on
  every pending row, which was written at the moment of asking.
- **One predicate says whether a row holds a request:**
  `status = 'pending' OR (status = 'active' AND requested_at IS NOT NULL)`
  (`openRequest` in `memberships.go`). The status is checked in both arms,
  so a stale `requested_at` on a row that has since left or been banned
  never reads as a request, and a pending row written before the column (a
  seamrip archive, a seed) still does.
- **Ending a request ends only the request.** Withdrawal and rejection
  clear `requested_at` and `join_message`; a pending row goes to `left` as
  it did, and a follower's row stays a follow. Approval makes the row
  `member / active` either way. A follower approved gets today as their
  `joined_at`, the day they became a member, as a follower joining an open
  patch already does.
- **Each verb ends the one thing it names, in both directions.** 088
  settled that withdrawing is not leaving. The converse holds: unfollowing
  is not withdrawing. A follower with an open request who unfollows keeps
  the request, and the row falls back to the `pending` shape. A requester
  with no standing who presses Follow becomes a follower and keeps the
  request.
- **A ban ends both.** There is no answer left to give, so the request and
  its notification go with the follow.

**The pages say both.** The relationship row shows the standing control
and the request control side by side: a follower who asked sees Following
and Membership requested; somebody who asked without following sees Follow
and Membership requested. The request control takes the member rung's
place, because it is that rung, asked for. My Patches lists such a follower
under Following and under Requested, and each button ends only what it
names. The admin's queue marks a request from a follower, because rejecting
it leaves them following.

`GET /me/nodes` gains `requested` (bool) and `requested_at`, because
`status` alone cannot say that a follower has asked. Clients reading
`status === 'pending'` as "has asked" miss followers' requests and must read
`requested` instead.

## Considered

**Restore the follow on withdrawal or rejection.** Remember that the
request came from a follower and put `follower / active` back when it ends.
The smallest change, and it repairs the outcome. It leaves the person
unfollowed for the whole wait, which is when the patch's events matter to
them most, and it keeps the request in the rung's place, which is the
actual mistake.

**A `membership_requests` table.** The cleanest separation, and what 088
weighed and declined. A request now has more state of its own than when 088
decided, so the argument is closer. It was not taken because every request
reader already keys on the membership row: notifications tie to
`membership_id` (migration 20261111T225259), approval and rejection go
through `UpdateMember` on that row, and the admin queue is a `ListMembers`
filter. One nullable column moves less and keeps one row per person per
patch true.

**Asking also follows.** Make every request follow the person too, so
nobody who asked is outside the feed. Not taken: following is the person's
own choice, and somebody who asked without following can now follow in one
press while they wait.

## Consequences

- `UNIQUE(user_id, node_id)` still means one row per person per patch, and
  still buys one open request per person per patch: a second request is a
  409 from either shape.
- Every reader of a request uses `openRequest`, or reads `requested` from
  `me/nodes`. A new reader testing `status = 'pending'` alone will miss
  followers' requests. That is the trade for not migrating every pending row
  into a new shape.
- `requested_at` travels in a seamrip, beside the row it belongs to. An
  archive older than the column carries none, and its requests are all
  `pending` rows, which the predicate still finds.
- Inviting a follower was still refused ("already in this patch") when
  this was decided, even though docs/adr/117 tells an admin to invite a
  follower rather than promote them. That gap was closed the same day by
  docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md, in the same
  shape as this record. Inviting a follower who has asked still points at
  their request instead.

`internal/handler/a_request_sits_beside_a_follow_test.go` holds each of
these.
