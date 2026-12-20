-- Outcome notes: what happens next, written after a proposal settles
-- (docs/adr/2026-12-06-a-decision-says-what-happens-next.md).
--
-- Append-only. A note is never edited and never deleted: a correction is a
-- new note, and a withdrawn one is struck, which blanks its body and keeps
-- the row so the page can say a note was withdrawn, by whom and when.
-- review_on is a calendar date, not an instant: the one reminder it earns
-- is for a day, whatever zone the writer keeps.
CREATE TABLE proposal_outcomes (
    id TEXT PRIMARY KEY,
    proposal_id TEXT NOT NULL REFERENCES proposals(id) ON DELETE CASCADE,
    author_id TEXT NOT NULL REFERENCES users(id),
    body TEXT NOT NULL,
    review_on TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    struck_at TEXT,
    struck_by TEXT REFERENCES users(id)
);

CREATE INDEX idx_proposal_outcomes_proposal ON proposal_outcomes(proposal_id, created_at);

-- What the hourly review sweep reads: only notes with a live date.
CREATE INDEX idx_proposal_outcomes_review ON proposal_outcomes(review_on)
    WHERE review_on IS NOT NULL AND struck_at IS NULL;
