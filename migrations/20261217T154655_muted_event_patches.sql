-- A reader can mute one patch's events
-- (docs/adr/2026-12-17-a-reader-can-mute-a-patchs-events-in-the-events-list.md).
--
-- One row per pair: who muted, which patch, when. The row leaves that
-- patch's events out of the whole-quilt Events list for that person and
-- changes nothing else. It is private to them: no admin surface lists it,
-- and making or lifting one writes no audit-log line.
--
-- Account deletion leaves a tombstone in users (docs/adr/086), so the
-- user_id cascade never fires; the deletion boundary erases the rows
-- explicitly.
CREATE TABLE muted_event_patches (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (user_id, node_id)
);
CREATE INDEX idx_muted_event_patches_node ON muted_event_patches(node_id);
