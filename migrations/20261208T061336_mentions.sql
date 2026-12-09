-- Mentions (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md).
--
-- One row per person per post. The post's stored text carries a token,
-- @{m:N}, and the row with slot N on that post says who it is. The name is
-- read from users at read time, never stored, so a deleted account reads as
-- "Deleted account" (docs/adr/086) and a renamed one under its new name.
--
-- Exactly one of the three parents is set. They are three columns rather
-- than a type and an id so each is a real foreign key: deleting a notice, a
-- reply or a comment takes its mentions with it, and a seamrip import can
-- remap each id like any other.
--
-- A row is never removed by an edit: it is also the record that this person
-- was already rung for this post (decision 10).
--
-- user_id has no ON DELETE: an account is never deleted from users, it
-- becomes a tombstone, and the mention then points at the tombstone.
CREATE TABLE mentions (
    id TEXT PRIMARY KEY,
    notice_id TEXT REFERENCES notices(id) ON DELETE CASCADE,
    reply_id TEXT REFERENCES notice_replies(id) ON DELETE CASCADE,
    comment_id TEXT REFERENCES proposal_comments(id) ON DELETE CASCADE,
    slot INTEGER NOT NULL,
    user_id TEXT NOT NULL REFERENCES users(id),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    CHECK ((notice_id IS NOT NULL) + (reply_id IS NOT NULL) + (comment_id IS NOT NULL) = 1)
);
CREATE UNIQUE INDEX idx_mentions_notice ON mentions(notice_id, slot) WHERE notice_id IS NOT NULL;
CREATE UNIQUE INDEX idx_mentions_reply ON mentions(reply_id, slot) WHERE reply_id IS NOT NULL;
CREATE UNIQUE INDEX idx_mentions_comment ON mentions(comment_id, slot) WHERE comment_id IS NOT NULL;
CREATE INDEX idx_mentions_user ON mentions(user_id);
