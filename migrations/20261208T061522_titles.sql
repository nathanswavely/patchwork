-- A title is a label and never a power (GitHub issue 551).
--
-- "Treasurer", "Booking": a short display-only label on a membership and on
-- a seat of an elected patch. It grants nothing. No handler reads it to
-- decide anything, and TestNoHandlerBranchesOnATitle holds the code to that.
--
-- The column is named title_label on both tables so that it can be found:
-- `title` is a proposal's, a notice's and a charter's word already, and a
-- test that guards a column has to be able to tell it from those.
ALTER TABLE memberships ADD COLUMN title_label TEXT;

-- A seat's title belongs to the chair and outlives whoever sits in it.
ALTER TABLE seats ADD COLUMN title_label TEXT;

-- A membership's title belongs to that membership and ends with it, exactly
-- as the per-patch name does (20261208T060611_patch_name.sql): one trigger on
-- the row's state, so no way out of a patch has to remember.
CREATE TRIGGER memberships_title_label_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN NEW.title_label IS NOT NULL
 AND (NEW.status <> 'active' OR NEW.role NOT IN ('member', 'admin'))
BEGIN
  UPDATE memberships SET title_label = NULL WHERE id = NEW.id;
END;
