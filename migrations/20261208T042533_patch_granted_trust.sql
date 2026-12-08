-- A patch's own admins may give the trusted-contributor grant
-- (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md).
--
-- `source` says how a per-patch grant came to be, and until now every way
-- was the instance admin's: approving a suggestion, answering a request, or
-- granting outright. A fourth joins them, `patch`, written by an admin of an
-- active patch about that patch's own calendar. It is the only source the
-- gates on an active patch accept (decision 4), so the column is where the
-- two granters are told apart.
--
-- A CHECK cannot be altered in place, so the table is rebuilt. Nothing
-- references it, so there are no child rows to set aside (compare
-- 20260919T155435_event_visibility_tiers.sql, where there were four).

CREATE TABLE node_trusted_contributors_new (
  user_id    TEXT NOT NULL REFERENCES users(id),
  node_id    TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  granted_by TEXT NOT NULL REFERENCES users(id),
  granted_at TEXT NOT NULL,
  source     TEXT NOT NULL CHECK (source IN ('suggestion', 'request', 'admin', 'patch')),
  PRIMARY KEY (user_id, node_id)
);

INSERT INTO node_trusted_contributors_new (user_id, node_id, granted_by, granted_at, source)
  SELECT user_id, node_id, granted_by, granted_at, source FROM node_trusted_contributors;

DROP TABLE node_trusted_contributors;
ALTER TABLE node_trusted_contributors_new RENAME TO node_trusted_contributors;

CREATE INDEX idx_node_trusted_contributors_node ON node_trusted_contributors(node_id);
