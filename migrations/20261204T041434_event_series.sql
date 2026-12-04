-- A repeating event, for patches that write their own calendar
-- (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
--
-- A series is a rule and a template. It is never listed, counted or shown
-- as an event itself: the hourly pass materializes its occurrences into
-- ordinary `events` rows up to the same horizon an imported feed uses
-- (docs/adr/031), so every list, feed, map and count already understands
-- them. What ties a row back to its rule is the pair of columns below.
CREATE TABLE event_series (
    id               TEXT PRIMARY KEY,
    node_id          TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    created_by       TEXT NOT NULL REFERENCES users(id),
    -- JSON: {"freq","interval","weekdays","ordinal","until"}. Validated in
    -- Go (eventsource.Rule); never an RRULE string from a client.
    rule             TEXT NOT NULL,
    -- The first occurrence, as an instant, exactly as events.starts_at
    -- holds one. The wall clock every later occurrence keeps is this
    -- instant read in the series' zone.
    starts_at        TEXT NOT NULL,
    duration_seconds INTEGER NOT NULL DEFAULT 0,
    -- NULL inherits the patch's zone, as on an event (docs/adr/045).
    timezone         TEXT,
    title            TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '',
    location         TEXT NOT NULL DEFAULT '',
    visibility       TEXT NOT NULL DEFAULT 'public' CHECK (visibility IN ('public', 'followers', 'members')),
    image_url        TEXT NOT NULL DEFAULT '',
    image_alt        TEXT NOT NULL DEFAULT '',
    event_url        TEXT NOT NULL DEFAULT '',
    ai_use           TEXT,
    image_ai         TEXT,
    created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX idx_event_series_node ON event_series(node_id);

-- A date the series must not put back: one that was deleted, or one that
-- was edited on its own and so stopped following the rule. Keyed by the
-- local calendar date, which survives the series changing its time of day.
CREATE TABLE event_series_skips (
    series_id  TEXT NOT NULL REFERENCES event_series(id) ON DELETE CASCADE,
    occurrence TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (series_id, occurrence)
);

-- NULL series_id is an ordinary event, including one detached from its
-- series. series_occurrence is the local date (YYYY-MM-DD) the rule
-- produced this row for.
ALTER TABLE events ADD COLUMN series_id TEXT REFERENCES event_series(id) ON DELETE SET NULL;
ALTER TABLE events ADD COLUMN series_occurrence TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX idx_events_series_occurrence
    ON events(series_id, series_occurrence) WHERE series_id IS NOT NULL;
