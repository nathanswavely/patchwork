-- A suspended account signs in to one page
-- (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md), and
-- one thing it can do there is ask the people who run the quilt to look
-- again. That appeal is a message in the same queue as the rest, topic
-- 'account', marked here so the queue can say what it is and the page can
-- find the person's own. A column rather than a fifth topic, because the
-- topic CHECK would take a table rebuild and an appeal is about an account.
ALTER TABLE label_messages ADD COLUMN appeal INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_label_messages_appeal ON label_messages(sender_id, appeal);
