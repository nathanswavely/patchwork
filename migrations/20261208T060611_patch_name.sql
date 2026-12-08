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
CREATE TRIGGER memberships_patch_name_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN NEW.patch_name IS NOT NULL
 AND (NEW.status <> 'active' OR NEW.role NOT IN ('member', 'admin'))
BEGIN
  UPDATE memberships SET patch_name = NULL WHERE id = NEW.id;
END;
