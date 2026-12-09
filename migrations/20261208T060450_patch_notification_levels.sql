-- A person's own notification setting for one patch (issue #557).
--
-- The third layer. notification_preferences is the person's choice per type
-- and channel for the whole account; patch_notification_config is the
-- patch's admins choosing which categories the patch sends. This one is the
-- person again, about one patch: 'important' or 'nothing'. There is no row
-- for "everything", which is the default, so the table holds only the
-- patches somebody has quieted.
--
-- It can only subtract. Nothing reads a row here as a reason to deliver.
CREATE TABLE patch_notification_levels (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    level TEXT NOT NULL CHECK (level IN ('important', 'nothing')),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (user_id, node_id)
);
CREATE INDEX idx_patch_notification_levels_node ON patch_notification_levels(node_id);
