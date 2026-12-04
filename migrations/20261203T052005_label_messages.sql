-- The Label takes a message (docs/adr/2026-12-02-the-label-takes-a-message.md).
--
-- One row per message sent to the people who run this quilt. sender_id is
-- NULL when the sender was signed out, and reply_to is an address a signed-out
-- sender chose to give; a signed-in sender's own account is the way to answer
-- them, so reply_to stays empty then. page, quilt_version and client are kept
-- only for topic 'broken' (quilt_version is the server's own, never the
-- request's).
--
-- No foreign keys on purpose. Account deletion leaves a tombstone in users
-- (docs/adr/086), so a cascade never fires, and a message is the quilt's
-- record, like a report.
CREATE TABLE label_messages (
    id            TEXT PRIMARY KEY,
    sender_id     TEXT,
    reply_to      TEXT NOT NULL DEFAULT '',
    topic         TEXT NOT NULL CHECK (topic IN ('person_or_post', 'account', 'broken', 'other')),
    body          TEXT NOT NULL,
    page          TEXT NOT NULL DEFAULT '',
    quilt_version TEXT NOT NULL DEFAULT '',
    client        TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'handled', 'dismissed')),
    handled_by    TEXT,
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_label_messages_status ON label_messages(status, created_at);
