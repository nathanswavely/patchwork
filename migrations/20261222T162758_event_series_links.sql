-- A repeating event keeps its co-hosts
-- (docs/adr/2026-12-22-a-repeating-event-keeps-its-co-hosts.md).
--
-- One row is one patch co-hosting one series. The owner's side asks, the
-- co-host's admins confirm once, and the confirmed row is copied onto each
-- upcoming date as an ordinary event_links row, and onto each new date as
-- the hourly pass adds it. Every reader keeps reading event_links; nothing
-- but the series code reads this table.
--
-- No initiated_by: only the owner's side asks for a whole series. A patch
-- asking to be added still asks per date, through event_links.
CREATE TABLE event_series_links (
    id TEXT PRIMARY KEY,
    series_id TEXT NOT NULL REFERENCES event_series(id) ON DELETE CASCADE,
    node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed')),
    requested_by TEXT NOT NULL REFERENCES users(id),
    can_edit INTEGER NOT NULL DEFAULT 0 CHECK (can_edit IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    confirmed_at TEXT,
    UNIQUE (series_id, node_id)
);
CREATE INDEX idx_event_series_links_node ON event_series_links(node_id, status);
