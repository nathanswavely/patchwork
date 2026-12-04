-- A report nobody answers goes up a step
-- (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md).
--
-- A comment report is routed to its patch (node_id) and stays there. When it
-- has waited a day the sweep stamps the moment here, tells the instance's
-- admins once, and the instance queue starts listing it. NULL means it never
-- went up a step: every notice, reply and instance-level report, and any
-- comment report still inside its day or answered in time.
ALTER TABLE content_reports ADD COLUMN escalated_at TEXT;
CREATE INDEX idx_content_reports_escalated ON content_reports(escalated_at) WHERE escalated_at IS NOT NULL;
