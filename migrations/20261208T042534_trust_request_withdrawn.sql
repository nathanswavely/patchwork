-- A waiting trust request can be withdrawn
-- (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
-- decision 12).
--
-- `withdrawn` joins the statuses. It is its own word and not `moot` or
-- `declined`: moot is the request the world answered (every patch it named
-- was claimed), declined is an admin's answer and starts a cooldown, and
-- withdrawn is the asker changing their mind before anyone answered, which
-- starts none.
--
-- A CHECK cannot be altered in place, so the table is rebuilt.
-- trust_request_nodes references it with ON DELETE CASCADE, the runner wraps
-- this file in a transaction, and PRAGMA foreign_keys cannot be turned off
-- inside one, so a plain DROP TABLE would take every named patch off every
-- request. The child rows are set aside and put back, as
-- 20260919T155435_event_visibility_tiers.sql does for the tables that hang
-- off events.

CREATE TEMP TABLE _mig_trust_request_nodes AS SELECT * FROM trust_request_nodes;

CREATE TABLE trust_requests_new (
  id            TEXT PRIMARY KEY,
  user_id       TEXT NOT NULL REFERENCES users(id),
  scope         TEXT NOT NULL CHECK (scope IN ('all', 'patches')),
  message       TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL CHECK (status IN ('pending', 'approved', 'declined', 'moot', 'withdrawn')) DEFAULT 'pending',
  note          TEXT NOT NULL DEFAULT '',
  granted_scope TEXT,
  decided_by    TEXT REFERENCES users(id),
  decided_at    TEXT,
  created_at    TEXT NOT NULL
);

INSERT INTO trust_requests_new
  (id, user_id, scope, message, status, note, granted_scope, decided_by, decided_at, created_at)
  SELECT id, user_id, scope, message, status, note, granted_scope, decided_by, decided_at, created_at
  FROM trust_requests;

DROP TABLE trust_requests;
ALTER TABLE trust_requests_new RENAME TO trust_requests;

CREATE INDEX idx_trust_requests_user_status ON trust_requests(user_id, status);

INSERT INTO trust_request_nodes SELECT * FROM _mig_trust_request_nodes;
DROP TABLE _mig_trust_request_nodes;
