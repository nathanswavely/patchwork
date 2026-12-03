# An invitation sits beside a follow

**Status:** accepted, 2026-12-02. Amends docs/adr/098's invitation storage;
closes the gap docs/adr/2026-12-02-a-request-sits-beside-a-follow.md left
open; makes docs/adr/117's advice something an admin can follow.

## Context

docs/adr/117 stopped the role dropdown promoting a follower. Its refusal tells
the admin what to do instead: "invite them to join, or let them become a
member themselves". The first half could not be done. `InviteMember` refused
any target whose row was `status = 'active'`, and a follower's row is
`role = 'follower', status = 'active'`, so the invitation answered "already in
this patch". An admin who read 117's message and did as it said got a 409.

The cause is the one the request ADR found from the other side. `memberships`
is `UNIQUE(user_id, node_id)`, and docs/adr/098 stored an invitation as the
row state (`role = 'member', status = 'invited'`). A follower's row already
holds their standing, so there was nowhere to put the invitation except over
the follow, and the route rightly refused to overwrite a relationship.
Overwriting would also have been wrong for the person: a follower who
declined would have been left following nothing, exactly the failure the
request ADR fixed for withdrawals.

The same shape ran the other way. Somebody invited without following who
pressed Follow got a 409, "accept or decline the invitation", because
following would have replaced the invitation with less.

## Decision

**An invitation sits beside the person's standing instead of replacing it,**
the way a request does.

- **`memberships.invited_at` marks an open invitation.** On a follower's row
  the standing stays (`role = 'follower', status = 'active'`), and
  `invited_at` carries the invitation, with `invited_by` beside it as before.
  An invitation to somebody with no standing is still `status = 'invited'`,
  as 098 has it, and gets `invited_at` too, so "when were they asked" is one
  column. joined_at cannot say it for a follower: theirs is the day they
  followed. The migration fills `invited_at` from `joined_at` on every
  invited row, which was written at the moment of inviting.
- **One predicate says whether a row holds an invitation:**
  `status = 'invited' OR (status = 'active' AND role = 'follower' AND
  invited_at IS NOT NULL)` (`openInvitation` in `invitations.go`). The role
  is checked because a follower is the only standing an invitation can sit
  beside; a member or admin has nothing to be asked into. The status is
  checked in both arms, as in `openRequest`, so a stale `invited_at` on a row
  that has since left or been banned never reads as one.
- **Accepting makes a member on the same row,** by Accept or by Become a
  member, which accepts rather than asks even on an approval-required patch:
  the admin already asked. A follower who accepts gets today as `joined_at`,
  the day they became a member, as a follower approved does.
- **Declining and rescinding end only the invitation.** An invitation with
  no standing is deleted, as 098 has it. A follower's row stays a follow and
  loses `invited_at` and `invited_by`. Neither is a quieter way to unfollow
  anybody.
- **Each verb ends or starts the one thing it names.** Unfollowing does not
  answer the invitation: the row falls back to `status = 'invited'`. Somebody
  invited without following who presses Follow becomes a follower and keeps
  the invitation; that used to be a 409, and the reason for it is gone.
- **A ban ends both.** An invitation outliving a ban would be the quiet
  un-ban `InviteMember` already refuses.
- **Requests and invitations do not overlap.** Inviting a follower who has
  asked still points the admin at Approve, and a follower who is invited and
  presses Become a member accepts, so a row never holds both.

**The pages say both.** A follower who is invited sees Following and the two
answers side by side; Decline leaves them following. Somebody invited
without following sees the answers where Follow would be, as before. On
Patch Settings → Members each follower row carries an Invite button, or an
"invited" mark when one is open, so 117's advice is one press on the row it
is about. The admin's invited list and `GET /users/me/invitations` gain
`following` (bool), because rescinding or declining a follower's invitation
leaves them following, and the reader should know that before pressing.
`status` on `/users/me/invitations` stays `invited` for both shapes: it names
the item, an invitation, not the row.

`GET /me/nodes` is unchanged. It serves a follower's row as a follow, which
is what it is; the invitation is read from `/users/me/invitations`, as it
always was. Unlike a request, there was already a separate reader to carry
it.

## Considered

**Let the invitation overwrite the follow.** Make an invited follower a
`status = 'invited'` row and restore the follow if they decline. The
smallest change, and the one the request ADR rejected for requests: the
person stops following while they decide, and the follow has to be
remembered somewhere to be put back.

**Promote on invitation, skip the answer.** Treat an admin inviting a
follower as making them a member. That is the dropdown 117 removed, under a
different name: consent is the point of an invitation.

**A `membership_invitations` table.** Cleaner, and declined for the reason
the request ADR declined a requests table: every reader keys on the
membership row, and one nullable column moves less while keeping one row per
person per patch true.

## Consequences

- Every reader of an invitation uses `openInvitation`. A new reader testing
  `status = 'invited'` alone will miss followers' invitations.
- An invited follower counts as a follower and nothing more: in
  `follower_count`, in My Quilt, in feeds. Nothing that counts members or
  voters reads `invited_at`.
- `viewer_standing` reports `follower` for an invited follower, because the
  follow is the standing. The invitation is not shown on cards.
- `invited_at` travels in a seamrip beside `invited_by`. An archive older
  than the column carries none, and its invitations are all `invited` rows,
  which the predicate still finds. The personal export carries it too.
- The request ADR's note that inviting a follower is still refused is
  superseded by this record.

`internal/handler/an_invitation_sits_beside_a_follow_test.go` holds each of
these.
