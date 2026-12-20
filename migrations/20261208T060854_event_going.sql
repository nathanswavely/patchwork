-- A person can say they are going to an event
-- (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md).
--
-- One row per person per event. Nothing reads this table to list people:
-- the person reads their own rows, and the event's hosts read a count.
-- user_id references users so the account-deletion walk finds the table and
-- demands a rule for it; the tombstone of docs/adr/086 means that reference
-- never cascades, so the purge is by name. Deleting an event does cascade.
CREATE TABLE event_going (
    event_id   TEXT NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users(id),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (event_id, user_id)
);
CREATE INDEX idx_event_going_user ON event_going(user_id);
