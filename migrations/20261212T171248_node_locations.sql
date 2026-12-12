-- A patch may be in more than one place
-- (docs/adr/2026-12-12-a-patch-may-be-in-more-than-one-place.md).
--
-- The patch's first location stays where it has always been, in
-- nodes.address, nodes.latitude and nodes.longitude, so nothing here
-- backfills and every reader of those columns reads what it read before.
-- A row here is one more place: a name, an address in prose, and an
-- optional marker. As on the patch itself, an address never implies a
-- marker, and a marker is both numbers or neither.
CREATE TABLE node_locations (
    id          TEXT PRIMARY KEY,
    node_id     TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    label       TEXT NOT NULL DEFAULT '',
    address     TEXT NOT NULL DEFAULT '',
    latitude    REAL,
    longitude   REAL,
    -- The order the patch's admins keep them in.
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    CHECK ((latitude IS NULL) = (longitude IS NULL))
);

CREATE INDEX idx_node_locations_node ON node_locations(node_id, position);
