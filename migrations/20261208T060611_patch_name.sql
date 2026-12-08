-- A person may go by another name in a patch
-- (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md).
--
-- The name a member goes by in this one patch. NULL means the account's
-- display name, which is what every row said before this.
ALTER TABLE memberships ADD COLUMN patch_name TEXT;

-- The name ends with the membership (decision 3). A trigger and not a line in
-- each handler, because there are many ways out of a patch (leaving, removal,
-- a ban, a ban lifting to 'left', demotion to follower) and a name left on a
-- row that is no longer a membership would come back the day the person
-- rejoined. The inner UPDATE touches neither status nor role, so it does not
-- fire this again.
--
-- One way out is not an ending yet. A removal proposal may open with an
-- interim ban (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md):
-- the row goes to 'banned' while the members vote, and if the vote does not
-- carry the person is "back as you were". So a row banned while such a
-- proposal is open keeps this column. When the vote carries, the proposal has
-- already left 'open' by the time the ban or removal is written, and this
-- fires then.
CREATE TRIGGER memberships_patch_name_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN NEW.patch_name IS NOT NULL
 AND (NEW.role NOT IN ('member', 'admin')
      OR (NEW.status <> 'active'
          AND NOT (NEW.status = 'banned' AND EXISTS (
                SELECT 1 FROM proposals p
                 WHERE p.node_id = NEW.node_id AND p.target_user_id = NEW.user_id
                   AND p.removal IS NOT NULL AND p.interim_ban = 1 AND p.status = 'open'))))
BEGIN
  UPDATE memberships SET patch_name = NULL WHERE id = NEW.id;
END;
