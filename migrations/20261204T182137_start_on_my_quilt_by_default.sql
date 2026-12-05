-- A signed-in person starts on their own quilt
-- (docs/adr/2026-12-04-a-signed-in-person-starts-on-their-own-quilt.md).
--
-- Migration 036 made "start on My Quilt" an opt-in with DEFAULT 0. The
-- default flips to on. SQLite cannot change a column's default without
-- rebuilding the table, and users is the table every RESTRICT foreign key
-- points at, so the default lives where accounts are made instead
-- (internal/auth/signup.go, internal/auth/invite.go, seamrip.Import) and
-- this backfill turns it on for everyone who already has an account.
--
-- Nobody could have chosen 0 on purpose in a way this tells apart: off was
-- the default, so a 0 is almost always a person who never opened the
-- setting. The setting stays, and anyone can turn it back off.

UPDATE users SET start_on_my_quilt = 1;
