-- Reactions on notices and on notice replies
-- (docs/adr/2026-12-08-a-notice-and-a-reply-take-reactions.md).
CREATE TABLE notice_reactions (
  id TEXT PRIMARY KEY,
  notice_id TEXT NOT NULL REFERENCES notices(id) ON DELETE CASCADE,
  user_id TEXT NOT NULL REFERENCES users(id),
  emoji TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  UNIQUE(notice_id, user_id, emoji)
);

CREATE TABLE notice_reply_reactions (
  id TEXT PRIMARY KEY,
  reply_id TEXT NOT NULL REFERENCES notice_replies(id) ON DELETE CASCADE,
  user_id TEXT NOT NULL REFERENCES users(id),
  emoji TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
  UNIQUE(reply_id, user_id, emoji)
);
