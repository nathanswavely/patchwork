-- A patch can be joined by a link or an emailed invitation
-- (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md).
--
-- docs/adr/001 left patch-scoped invite links for a design of their own, and
-- docs/adr/098 gave a patch's admins one way to ask somebody in: by username,
-- which needs the person to have an account and the admin to know its handle.
-- This table is the other two ways. Neither one admits anybody. A row is a
-- way to reach the patch's Join button; the membership is still made by the
-- person pressing it, signed in, through the same write an accepted
-- invitation makes (acceptInvitedRow).
--
-- kind = 'link': one per patch at most, used by many people until it
-- expires or an admin turns it off, which deletes the row. Its token is kept
-- readable beside the hash, because an admin has to be able to copy the same
-- link again next week and print it on a flyer. What it opens is membership
-- of one patch, never an account or a session.
--
-- kind = 'email': one per address per patch, used once. Only the hash is
-- kept, since the only copy that matters is the one in the mailbox. The row
-- is deleted when it is used or taken back, so the address is held only
-- while the invitation is open.
CREATE TABLE patch_invites (
  id TEXT PRIMARY KEY,
  node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('link', 'email')),
  token TEXT,
  token_hash TEXT NOT NULL UNIQUE,
  email TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL REFERENCES users(id),
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  sent_at TEXT,
  expires_at TEXT NOT NULL,
  use_count INTEGER NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX idx_patch_invites_one_link ON patch_invites(node_id) WHERE kind = 'link';
CREATE UNIQUE INDEX idx_patch_invites_one_per_address ON patch_invites(node_id, email) WHERE kind = 'email';
