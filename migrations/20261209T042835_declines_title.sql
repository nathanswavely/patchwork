-- A holder's removal of their title sticks
-- (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md, the
-- section on titles).
--
-- A title is given by a patch's admins and shown beside a person's name,
-- there and on their profile. The holder could remove it and an admin could
-- put it straight back, any number of times. This column is the holder's
-- answer to that: set when they remove a title, and while it stands the
-- patch's admins cannot give that membership another. Only the holder
-- turns it off again.
--
-- It is a fact about the holder's wishes and not about the title: nothing
-- reads title_label to decide this, so TestNoHandlerBranchesOnATitle holds.
ALTER TABLE memberships ADD COLUMN declines_title INTEGER NOT NULL DEFAULT 0;

-- It belongs to that membership and ends with it, exactly as the title does
-- (20261208T061522_titles.sql), including the one exception: a row held out
-- by an interim ban while its removal vote is open keeps it, because if the
-- vote does not carry the person is back as they were.
CREATE TRIGGER memberships_declines_title_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN NEW.declines_title <> 0
 AND (NEW.role NOT IN ('member', 'admin')
      OR (NEW.status <> 'active'
          AND NOT (NEW.status = 'banned' AND EXISTS (
                SELECT 1 FROM proposals p
                 WHERE p.node_id = NEW.node_id AND p.target_user_id = NEW.user_id
                   AND p.removal IS NOT NULL AND p.interim_ban = 1 AND p.status = 'open'))))
BEGIN
  UPDATE memberships SET declines_title = 0 WHERE id = NEW.id;
END;
