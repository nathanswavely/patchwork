-- An event may say it is a paid one
-- (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
--
-- 'paid', or NULL for unsaid, which is what every existing event is and
-- what every imported event stays. NULL never means free: nothing derives an answer from a
-- title, a description, a feed or a price of zero.
--
-- No CHECK on purpose. The proposed
-- docs/adr/2026-11-02-an-event-says-what-it-costs-and-who-can-get-in.md
-- names more values for this same column (free, donation, notaflof), and a
-- CHECK added by ALTER TABLE can only be widened by rebuilding the table.
-- The value is validated in Go at every door that writes it
-- (internal/handler/event_admission.go).
ALTER TABLE events ADD COLUMN admission TEXT;

-- The template carries the answer to every date the rule makes.
ALTER TABLE event_series ADD COLUMN admission TEXT;
