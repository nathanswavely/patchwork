-- An event may be marked cancelled
-- (docs/adr/2026-12-23-a-cancelled-event-stays-and-says-so.md).
--
-- NULL for every event that is on, which is every existing one. A time
-- rather than a flag, so the record says when the mark was made. The row
-- stays where it was: every list, feed and page that showed the event
-- still shows it, with the mark.
ALTER TABLE events ADD COLUMN cancelled_at TEXT;
