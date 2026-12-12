-- A patch can change its address, and the old one keeps leading to it
-- (docs/adr/2026-12-07-a-patch-can-change-its-address.md).
--
-- One row per address a patch has given up. The slug is the primary key
-- because a retired address belongs to one patch for good: nobody else may
-- take it, since it is printed on that patch's flyers, stored in other
-- quilts' follows and subscribed to as a calendar feed. Taking an old
-- address back deletes its row; nothing else ever does.
CREATE TABLE node_slug_history (
    slug       TEXT PRIMARY KEY,
    node_id    TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    retired_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE INDEX idx_node_slug_history_node ON node_slug_history(node_id);
