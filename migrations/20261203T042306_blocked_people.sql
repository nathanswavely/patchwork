-- A person can block another person (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md).
--
-- One row per pair: who blocked, whom, when. The row changes the blocker's
-- own page and nobody else's, so nothing else in the schema moves. It is
-- private to the blocker: no admin surface lists it and making or lifting
-- one writes no audit-log line.
--
-- No foreign keys on purpose. Account deletion leaves a tombstone in users
-- (docs/adr/086), so ON DELETE CASCADE never fires; the deletion boundary
-- erases the rows on either side explicitly.
CREATE TABLE blocked_people (
    blocker_id TEXT NOT NULL,
    blocked_id TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (blocker_id, blocked_id)
);
CREATE INDEX idx_blocked_people_blocked ON blocked_people(blocked_id);
