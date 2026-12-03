-- A member is removed the way the patch decides
-- (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
--
-- Removing and banning become two acts. A removal is the row going to
-- status 'left', which needs no column. A ban is status 'banned', and may now
-- end: banned_until is when it lifts, NULL for a ban with no end. The hourly
-- sweep lifts an ended ban to 'left', so the person comes back through the
-- patch's ordinary door rather than being put back.
ALTER TABLE memberships ADD COLUMN banned_until TEXT;

-- A removal proposal is a 'membership' proposal with target_user_id, as a
-- nomination is, and this column is what tells the two apart. Not a new
-- proposal_type: that column's CHECK cannot change without rebuilding a table
-- several others hold foreign keys into, the reason migration 050 gave for
-- elections. NULL on every proposal that is not a removal.
ALTER TABLE proposals ADD COLUMN removal TEXT
	CHECK (removal IS NULL OR removal IN ('remove', 'ban'));

-- For a removal that bans: how many days the ban lasts once it takes effect.
-- NULL bans with no end. Days rather than a date, because the date the ban
-- starts is the day the vote carries, which nobody knows when proposing it.
ALTER TABLE proposals ADD COLUMN ban_days INTEGER
	CHECK (ban_days IS NULL OR ban_days > 0);

-- Whether an admin banned the person at once when this proposal opened. The
-- vote then settles it: carried, its outcome replaces the interim ban;
-- rejected, lapsed or withdrawn, the interim ban lifts and the person's
-- standing comes back as it was.
ALTER TABLE proposals ADD COLUMN interim_ban INTEGER NOT NULL DEFAULT 0;
