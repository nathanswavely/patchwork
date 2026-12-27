-- A volunteer may say how to reach them, and a phone number says whether
-- the person takes a call, a text or both
-- (docs/adr/2026-12-27-a-volunteer-says-how-to-reach-them.md).
--
-- help_volunteers.contact is the volunteer's own line for one kind of help,
-- free text like help_recipients.contact. It is theirs to set and to clear,
-- and it ends with the row: stepping back, leaving the patch, a ban and
-- account deletion already delete help_volunteers.
--
-- contact_call and contact_text are what the person ticked beside a phone
-- number. Both 0 means they did not say.

ALTER TABLE help_volunteers ADD COLUMN contact TEXT NOT NULL DEFAULT '';
ALTER TABLE help_volunteers ADD COLUMN contact_call INTEGER NOT NULL DEFAULT 0;
ALTER TABLE help_volunteers ADD COLUMN contact_text INTEGER NOT NULL DEFAULT 0;

ALTER TABLE help_recipients ADD COLUMN contact_call INTEGER NOT NULL DEFAULT 0;
ALTER TABLE help_recipients ADD COLUMN contact_text INTEGER NOT NULL DEFAULT 0;
