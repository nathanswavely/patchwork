-- No location is the main one
-- (docs/adr/2026-12-12-no-location-is-the-main-one.md).
--
-- A patch's locations are one list of equals. The first in the order its
-- admins keep still lives in nodes.address, nodes.latitude and
-- nodes.longitude, where every older reader looks, and this gives it the
-- one thing a node_locations row had that it did not: a name.
ALTER TABLE nodes ADD COLUMN location_label TEXT NOT NULL DEFAULT '';
