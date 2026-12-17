-- A patch may wear its logo
-- (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md).
--
-- The one image whose bytes the instance keeps, which is why it is its own
-- table and not a column on `nodes`: every reader of a patch selects that
-- row, and none of them should carry a blob along. One row a patch.
--
-- Both images are written by the server, never stored as sent. `png` is the
-- upload decoded and encoded again, at most 256 pixels square and 64 KB.
-- `print_mask` is the same picture reduced to one channel, which the quilt
-- tints in a single colour for the tile.
--
-- `status` is 'pending' until an instance admin approves it. A pending logo
-- is shown to the patch's own admins and to nobody else.
CREATE TABLE node_logos (
    node_id     TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
    png         BLOB NOT NULL,
    print_mask  BLOB NOT NULL,
    -- A short hash of `png`. It is in the image's address, so a replaced
    -- logo has a new address and the old one can be cached for good.
    version     TEXT NOT NULL,
    -- What the tile's print is coloured with: 'white', 'black', or a slot
    -- of the patch's bundle, '0' to '5'.
    print_in    TEXT NOT NULL DEFAULT 'white',
    status      TEXT NOT NULL DEFAULT 'pending',
    created_at  TEXT NOT NULL,
    decided_at  TEXT,
    -- The instance admin who approved it. An id and not a foreign key: the
    -- audit log is the record of who did what.
    decided_by  TEXT
);

CREATE INDEX idx_node_logos_status ON node_logos(status, created_at);
