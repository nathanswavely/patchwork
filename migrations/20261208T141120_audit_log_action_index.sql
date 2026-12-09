-- The moderation log reads audit_log by action
-- (docs/adr/2026-12-08-a-room-can-read-what-its-admins-did-to-keep-order.md).
--
-- audit_log grows without bound and is never pruned, and the moderation log
-- picks its rows by a short list of actions. Without this index every read
-- of the log walks the whole table; with it, a read touches only the
-- moderation rows, which are a small part of it.
CREATE INDEX idx_audit_log_action ON audit_log(action);
