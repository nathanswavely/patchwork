-- A patch sets up the help it gives: its areas, its kinds of help, and who
-- coordinates each kind
-- (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
-- amended by docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
--
-- This is the configuration only. No help request, volunteer or match has a
-- table yet, and no column here states a setting that nothing enforces
-- (docs/adr/049): review, dispatch and a recorded agreement arrive with the
-- code that reads them.

-- An area is a name on a list the patch's admins write (decision 2 of the
-- amending record): Southeast, Cabbage Hill, West End. Never a shape, and
-- nothing works out an area from an address. "Not sure" is not a row. It is
-- a request carrying no area, which goes to the coordinators who cover every
-- area.
CREATE TABLE help_areas (
    id          TEXT PRIMARY KEY,
    node_id     TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    -- The order the patch's admins keep them in.
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE INDEX idx_help_areas_node ON help_areas(node_id, position);

-- A kind of help is a named thing the patch offers: Rides, Yard work, Snow.
-- Its guidelines are the two texts the patch writes (decision 8), one for a
-- person asking and one for a person volunteering. Plain text.
CREATE TABLE help_kinds (
    id                    TEXT PRIMARY KEY,
    node_id               TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    name                  TEXT NOT NULL,
    description           TEXT NOT NULL DEFAULT '',
    active                INTEGER NOT NULL DEFAULT 1,
    guidelines_ask        TEXT NOT NULL DEFAULT '',
    guidelines_volunteer  TEXT NOT NULL DEFAULT '',
    position              INTEGER NOT NULL DEFAULT 0,
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL
);

CREATE INDEX idx_help_kinds_node ON help_kinds(node_id, position);

-- The short list of questions a kind asks a person who wants to volunteer
-- (decision 5). Plain text, no branching and no field types.
CREATE TABLE help_kind_questions (
    id          TEXT PRIMARY KEY,
    kind_id     TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE CASCADE,
    prompt      TEXT NOT NULL,
    required    INTEGER NOT NULL DEFAULT 0,
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL
);

CREATE INDEX idx_help_kind_questions_kind ON help_kind_questions(kind_id, position);

-- A coordinator is a grant on one kind of help, given by the patch's admins,
-- and never a role (decision 3 of the base record). It lives in its own
-- table, as the per-patch trust grant does, so nothing that reads
-- memberships mistakes it for a rung. all_areas = 1 covers every area and
-- the requests that carry none; all_areas = 0 covers the areas named in
-- help_coordinator_areas (decision 3 of the amending record).
CREATE TABLE help_kind_coordinators (
    kind_id     TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE CASCADE,
    user_id     TEXT NOT NULL REFERENCES users(id),
    all_areas   INTEGER NOT NULL DEFAULT 1,
    granted_by  TEXT NOT NULL REFERENCES users(id),
    granted_at  TEXT NOT NULL,
    PRIMARY KEY (kind_id, user_id)
);

CREATE INDEX idx_help_kind_coordinators_user ON help_kind_coordinators(user_id);

CREATE TABLE help_coordinator_areas (
    kind_id  TEXT NOT NULL,
    user_id  TEXT NOT NULL,
    area_id  TEXT NOT NULL REFERENCES help_areas(id) ON DELETE CASCADE,
    PRIMARY KEY (kind_id, user_id, area_id),
    FOREIGN KEY (kind_id, user_id) REFERENCES help_kind_coordinators(kind_id, user_id) ON DELETE CASCADE
);

CREATE INDEX idx_help_coordinator_areas_area ON help_coordinator_areas(area_id);

-- A coordinator must be an active member or admin of the patch, so the grant
-- ends with the membership. Triggers and not a line in each handler, for the
-- reason memberships_patch_name_ends gives: there are many ways out of a
-- patch (leaving, removal, a ban, demotion to follower, account deletion)
-- and a grant left behind would come back to life the day the person
-- rejoined. Unlike a patch name, an interim ban ends it at once: a person
-- held out of the room while their removal is voted on does not go on
-- reading the room's help requests, and an admin gives the grant again if
-- the vote does not carry.
CREATE TRIGGER memberships_help_coordinator_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN NEW.status <> 'active' OR NEW.role NOT IN ('member', 'admin')
BEGIN
  DELETE FROM help_kind_coordinators
   WHERE user_id = NEW.user_id
     AND kind_id IN (SELECT id FROM help_kinds WHERE node_id = NEW.node_id);
END;

CREATE TRIGGER memberships_help_coordinator_ends_on_delete
AFTER DELETE ON memberships
FOR EACH ROW
BEGIN
  DELETE FROM help_kind_coordinators
   WHERE user_id = OLD.user_id
     AND kind_id IN (SELECT id FROM help_kinds WHERE node_id = OLD.node_id);
END;
