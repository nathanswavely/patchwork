-- A membership request sits beside a follow instead of replacing it
-- (docs/adr/2026-12-02-a-request-sits-beside-a-follow.md).
--
-- memberships is UNIQUE(user_id, node_id), and a request used to be the row
-- state (role='member', status='pending'). A follower who asked to join had
-- their follow row rewritten into that request, so they stopped following
-- while they waited, and a withdrawal or a rejection set the row to 'left'
-- and never gave the follow back.
--
-- requested_at marks an open request on any row. On a follower's row the
-- standing stays (role='follower', status='active') and requested_at carries
-- the request. A request from somebody with no standing is still
-- status='pending', as docs/adr/088 left it, and gets requested_at too, so
-- "when did they ask" is one column. The predicate for an open request is
-- status = 'pending' OR (status = 'active' AND requested_at IS NOT NULL),
-- which still reads correctly on a row written before this column.
ALTER TABLE memberships ADD COLUMN requested_at TEXT;

-- A pending row was written, or rewritten, at the moment of asking, so its
-- joined_at is when the person asked.
UPDATE memberships SET requested_at = joined_at WHERE status = 'pending';
