-- A sense check asks a question and decides nothing
-- (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
--
-- It is a proposals row so it inherits the read gate, the discussion and the
-- revisions, flagged so every guard that treats an open proposal as an open
-- vote can be told otherwise. Its answers are not votes: they live in their
-- own table, the way election ballots do, so nothing that tallies a vote can
-- pick one up by accident. `state` carries 'sounding' and 'sounded'; it has no
-- CHECK constraint, like the 'lapsed' and 'unsettled' values before them.
ALTER TABLE proposals ADD COLUMN sense_check INTEGER NOT NULL DEFAULT 0;

CREATE TABLE sense_answers (
    id TEXT PRIMARY KEY,
    proposal_id TEXT NOT NULL REFERENCES proposals(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id),
    answer TEXT NOT NULL CHECK (answer IN ('good', 'better', 'rethink')),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (proposal_id, user_id)
);

-- No separate index on proposal_id: UNIQUE (proposal_id, user_id) already
-- builds one that serves every lookup by proposal.
