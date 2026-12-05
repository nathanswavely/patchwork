-- Credit is for adding, never for owning
-- (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
--
-- The person's own switch: name me on the patches I added. Off by default,
-- because nodes.submitted_by has been private until now, and turning it on
-- for everyone who already suggested a patch would make that fact public on
-- the day this ships.
ALTER TABLE users ADD COLUMN credit_added_patches INTEGER NOT NULL DEFAULT 0;

-- The owner's refusal: once a claimed patch's admins hide it, the patch
-- leaves its adder's profile list. submitted_by itself is never cleared;
-- only its display is the owner's to refuse.
ALTER TABLE nodes ADD COLUMN added_by_hidden INTEGER NOT NULL DEFAULT 0;
