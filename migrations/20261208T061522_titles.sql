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
--
-- One way out is not an ending yet. A removal proposal may open with an
-- interim ban (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md):
-- the row goes to 'banned' while the members vote, and if the vote does not
-- carry the person is "back as you were". So a row banned while such a
-- proposal is open keeps this column. When the vote carries, the proposal has
-- already left 'open' by the time the ban or removal is written, and this
-- fires then.
CREATE TRIGGER memberships_title_label_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN NEW.title_label IS NOT NULL
 AND (NEW.role NOT IN ('member', 'admin')
      OR (NEW.status <> 'active'
          AND NOT (NEW.status = 'banned' AND EXISTS (
                SELECT 1 FROM proposals p
                 WHERE p.node_id = NEW.node_id AND p.target_user_id = NEW.user_id
                   AND p.removal IS NOT NULL AND p.interim_ban = 1 AND p.status = 'open'))))
BEGIN
  UPDATE memberships SET title_label = NULL WHERE id = NEW.id;
END;
