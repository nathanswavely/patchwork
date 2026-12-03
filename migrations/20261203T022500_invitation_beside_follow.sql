-- An invitation sits beside a follow instead of being refused by it
-- (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md).
--
-- An invitation was the row state (role='member', status='invited'), and
-- memberships is UNIQUE(user_id, node_id), so a follower could not be invited
-- at all: InviteMember answered "already in this patch". docs/adr/117 tells an
-- admin to invite a follower instead of promoting them, which that refusal
-- made impossible.
--
-- invited_at marks an open invitation on any row. On a follower's row the
-- standing stays (role='follower', status='active') and invited_at carries
-- the invitation, with invited_by beside it. An invitation to somebody with
-- no standing is still status='invited', as docs/adr/098 left it, and gets
-- invited_at too, so "when were they asked" is one column rather than
-- joined_at on one shape and something else on the other. The predicate for
-- an open invitation is status = 'invited' OR (status = 'active' AND
-- role = 'follower' AND invited_at IS NOT NULL), which still reads correctly
-- on a row written before this column.
ALTER TABLE memberships ADD COLUMN invited_at TEXT;

-- An invited row's joined_at was written at the moment of inviting.
UPDATE memberships SET invited_at = joined_at WHERE status = 'invited';
