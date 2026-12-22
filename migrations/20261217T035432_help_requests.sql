-- A single request for help: a member asks a patch for themselves, or a
-- coordinator or admin enters one for somebody who phoned or walked in, and
-- a coordinator assigns one or more of the kind's volunteers to it
-- (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
-- decisions 1, 6, 9, 10, 12, 13 and 17; amended by
-- docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
--
-- Matches, occasions, the public help page and its status link are not here:
-- each arrives with the code that reads it (docs/adr/049).

-- Who may ask a kind of help for help. 'nobody' (the default) or 'members'
-- for now; 'anyone' arrives with the public help page. The set is checked in
-- Go in one place (validHelpAsksFrom) and not by a CHECK, so adding a value
-- needs no table rebuild. Off until a patch's admins turn it on, like
-- volunteers_ask: a door nobody chose is not opened by a migration.
ALTER TABLE help_kinds ADD COLUMN asks_from TEXT NOT NULL DEFAULT 'nobody';

-- So a request can name its kind and its patch in one foreign key, and the
-- database refuses a request whose kind is another patch's.
CREATE UNIQUE INDEX idx_help_kinds_id_node ON help_kinds(id, node_id);

-- The person a request is for. A member asking for themselves is a row with
-- their user_id, since their name is their account's, and the way to reach
-- them they gave when asking, if they gave one. A person with no account who
-- phoned or walked in is a row with a name and one way to reach them,
-- entered_by the coordinator or admin who took the call. erased_at is set when the name and contact were emptied
-- (decision 17), or when the account behind the row was deleted.
CREATE TABLE help_recipients (
    id          TEXT PRIMARY KEY,
    node_id     TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    user_id     TEXT REFERENCES users(id),
    name        TEXT NOT NULL DEFAULT '',
    contact     TEXT NOT NULL DEFAULT '',
    entered_by  TEXT REFERENCES users(id),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    erased_at   TEXT
);

-- A member is one recipient in a patch however many times they ask.
CREATE UNIQUE INDEX idx_help_recipients_member ON help_recipients(node_id, user_id) WHERE user_id IS NOT NULL;

-- One request for help. Its state is written in one Go file
-- (help_request_state.go) and nowhere else. Whether anybody is helping, and
-- whether enough are, is not stored here: it is read from
-- help_request_helpers, the one place that says who is on a request.
--
-- recipient_id NULL is a request for nobody in particular: the patch's own,
-- such as hands to staff an event or a clean-up of a shared lot. Only a
-- coordinator or admin enters one, it names no person and holds no contact,
-- and whoever coordinates it says whether it was done.
--
-- area_id NULL is "Not sure", or a patch that keeps no areas. address may be
-- empty: a phone call or a meal left at a door needs no visit. wanted_at and
-- wanted_until are an instant or a date, when the help is wanted. group_id
-- ties requests made together (a meal train's dated asks) and points at
-- nothing. confirmed_by is who said the help was done: the recipient, or a
-- coordinator for somebody with no account or for the patch's own request.
-- NULL on a confirmed request means nobody said otherwise within the wait
-- after it was marked given, and the sweep closed it (helpGivenConfirmAfter).
CREATE TABLE help_requests (
    id                TEXT PRIMARY KEY,
    node_id           TEXT NOT NULL,
    kind_id           TEXT NOT NULL,
    area_id           TEXT REFERENCES help_areas(id) ON DELETE SET NULL,
    recipient_id      TEXT REFERENCES help_recipients(id) ON DELETE RESTRICT,
    description       TEXT NOT NULL DEFAULT '',
    address           TEXT NOT NULL DEFAULT '',
    wanted_at         TEXT,
    wanted_until      TEXT,
    hands_wanted      INTEGER NOT NULL DEFAULT 1 CHECK (hands_wanted BETWEEN 1 AND 20),
    group_id          TEXT,
    state             TEXT NOT NULL DEFAULT 'received'
                      CHECK (state IN ('received', 'open', 'given', 'confirmed', 'declined', 'withdrawn')),
    entered_by        TEXT REFERENCES users(id),
    reviewed_by       TEXT REFERENCES users(id),
    reviewed_at       TEXT,
    declined_message  TEXT NOT NULL DEFAULT '',
    confirmed_by      TEXT REFERENCES users(id),
    closed_at         TEXT,
    erased_at         TEXT,
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    FOREIGN KEY (kind_id, node_id) REFERENCES help_kinds(id, node_id) ON DELETE RESTRICT
);

CREATE INDEX idx_help_requests_node_state ON help_requests(node_id, state, created_at, id);
CREATE INDEX idx_help_requests_kind ON help_requests(kind_id);
CREATE INDEX idx_help_requests_recipient ON help_requests(recipient_id);
CREATE INDEX idx_help_requests_closed ON help_requests(closed_at) WHERE erased_at IS NULL;

-- A volunteer on a request: assigned by a coordinator, then accepted, then
-- given. One row per person per request, so more than one can help, and
-- declining or being taken off deletes the row. The address and contact
-- reach a volunteer only once accepted_at is set (decision 9).
--
-- told_at is when this volunteer was told they were put on it, for this
-- assignment. A volunteer taken off is told so only where told_at is set,
-- so a person never hears they are no longer needed on something they never
-- heard of.
CREATE TABLE help_request_helpers (
    request_id   TEXT NOT NULL REFERENCES help_requests(id) ON DELETE CASCADE,
    user_id      TEXT NOT NULL REFERENCES users(id),
    assigned_by  TEXT REFERENCES users(id),
    assigned_at  TEXT NOT NULL,
    accepted_at  TEXT,
    given_at     TEXT,
    told_at      TEXT,
    PRIMARY KEY (request_id, user_id)
);

CREATE INDEX idx_help_request_helpers_user ON help_request_helpers(user_id);

-- When a volunteer was last told they were put on a request, and last told
-- they were taken off it, so putting somebody on and taking them off again
-- rings them at most once each a day. Kept apart from the helper row because
-- that is exactly the row that comes and goes, as help_volunteer_rings is.
CREATE TABLE help_request_rings (
    request_id       TEXT NOT NULL REFERENCES help_requests(id) ON DELETE CASCADE,
    user_id          TEXT NOT NULL REFERENCES users(id),
    assigned_at      TEXT,
    unassigned_at    TEXT,
    PRIMARY KEY (request_id, user_id)
);

-- A volunteer is a member or admin of the patch, so being on a request ends
-- with the membership, by triggers and not a line in each handler, for the
-- reason memberships_help_coordinator_ends gives: many ways out of a patch,
-- and a row left behind would hand an address to somebody who is no longer
-- there the day they came back.
--
-- Nothing else needs storing. Who is helping is these rows alone, so once a
-- person's row is gone the request shows fewer hands, or nobody, and the
-- coordinators see that on their list; the request stays open and is never
-- left with nobody responsible (decision 13). A row on help already given is
-- kept: it is the record of who went.
--
-- The house pattern of memberships_help_volunteer_ends: only on a transition
-- OUT of a membership, from a row that was an active (or interim-banned)
-- member or admin, so writing to a follower's row moves nothing. Kept through
-- an interim ban
-- (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md),
-- because a vote that does not carry puts the person "back as you were";
-- keeping the row opens nothing meanwhile, since every view of a request
-- asks for an active membership (helpRequestViewSQL). When the vote carries
-- the proposal has left 'open' by the time the removal or ban is written,
-- and this fires then, which is why OLD.status may be 'banned'. Any other ban
-- ends it at once.
CREATE TRIGGER memberships_help_helper_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN OLD.role IN ('member', 'admin') AND OLD.status IN ('active', 'banned')
     AND (NEW.role NOT IN ('member', 'admin')
          OR (NEW.status <> 'active'
              AND NOT (NEW.status = 'banned' AND EXISTS (
                    SELECT 1 FROM proposals p
                     WHERE p.node_id = NEW.node_id AND p.target_user_id = NEW.user_id
                       AND p.removal IS NOT NULL AND p.interim_ban = 1 AND p.status = 'open'))))
BEGIN
  DELETE FROM help_request_helpers
   WHERE user_id = NEW.user_id AND given_at IS NULL
     AND request_id IN (SELECT id FROM help_requests WHERE node_id = NEW.node_id);
END;

-- The same for a membership row deleted outright.
CREATE TRIGGER memberships_help_helper_ends_on_delete
AFTER DELETE ON memberships
FOR EACH ROW
WHEN OLD.role IN ('member', 'admin') AND OLD.status IN ('active', 'banned')
BEGIN
  DELETE FROM help_request_helpers
   WHERE user_id = OLD.user_id AND given_at IS NULL
     AND request_id IN (SELECT id FROM help_requests WHERE node_id = OLD.node_id);
END;
