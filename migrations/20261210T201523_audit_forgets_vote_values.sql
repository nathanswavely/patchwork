-- The audit log recorded how each person voted ({"value":"approve"}) beside
-- who they were, so any instance admin could read anybody's ballot. A vote
-- entry now records only that a vote was cast; this clears the value from
-- the entries already written. The votes table, which the tally reads, is
-- not touched.
UPDATE audit_log SET metadata = '{}' WHERE action = 'proposal.vote';
