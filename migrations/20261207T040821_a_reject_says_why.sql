-- A reject on a consensus proposal carries a reason: the comment it was
-- posted as. Deleting the comment clears the link and leaves the vote,
-- because a vote that a comment's deletion could cancel would let anyone who
-- may delete comments cancel a block.
ALTER TABLE votes ADD COLUMN comment_id TEXT REFERENCES proposal_comments(id) ON DELETE SET NULL;

-- The comment list asks, per comment, whether a vote points at it.
CREATE INDEX idx_votes_comment_id ON votes(comment_id);
