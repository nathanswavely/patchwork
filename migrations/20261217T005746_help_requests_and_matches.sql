-- Help requests, the people who volunteer for them, the matches that answer
-- help that comes round again, and the occasions that call on those matches
-- (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
-- amended by docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
--
-- The whole schema for the rest of help requests, laid down at once so the
-- slices that build on it each stay in files of their own. The words are
-- CONTEXT.md's "Help requests". Nothing here is read yet; each slice brings
-- the code that reads its tables.

-- Who may ask a kind of help for a hand: 'members' of the patch, or
-- 'anyone', a recipient who may have no account. Born closed
-- (docs/adr/2026-09-18-the-default-should-match-the-assumption.md): a patch
-- opens a kind to the public when it is ready to answer the public.
ALTER TABLE help_kinds ADD COLUMN open_to TEXT NOT NULL DEFAULT 'members'
    CHECK (open_to IN ('members', 'anyone'));

-- A volunteer: a person who asked to volunteer for one kind of help. It
-- carries no status of its own. A volunteer is approved area by area
-- (decision 4 of the amending record), so whether they are approved, and
-- where, is help_volunteer_areas. paused_at is the volunteer stepping back
-- for a while without losing what they were approved for.
CREATE TABLE help_volunteers (
    id          TEXT PRIMARY KEY,
    kind_id     TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE CASCADE,
    user_id     TEXT NOT NULL REFERENCES users(id),
    paused_at   TEXT,
    asked_at    TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    UNIQUE (kind_id, user_id)
);

CREATE INDEX idx_help_volunteers_user ON help_volunteers(user_id);

-- The areas a volunteer named, each answered on its own by a coordinator of
-- that area: approved for one and still waiting on another. area_id NULL
-- means the patch keeps no areas, and is answered by a coordinator who
-- covers every area.
CREATE TABLE help_volunteer_areas (
    id            TEXT PRIMARY KEY,
    volunteer_id  TEXT NOT NULL REFERENCES help_volunteers(id) ON DELETE CASCADE,
    area_id       TEXT REFERENCES help_areas(id) ON DELETE CASCADE,
    status        TEXT NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'active', 'declined')),
    answered_by   TEXT REFERENCES users(id),
    answered_at   TEXT,
    created_at    TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_help_volunteer_areas_one
    ON help_volunteer_areas(volunteer_id, COALESCE(area_id, ''));
CREATE INDEX idx_help_volunteer_areas_area ON help_volunteer_areas(area_id, status);

-- A volunteer's answers to the kind's questions (decision 5), read by the
-- coordinators who answer them. prompt keeps the question as it was asked,
-- so an answer still reads after the patch rewrites or removes the question.
CREATE TABLE help_volunteer_answers (
    id            TEXT PRIMARY KEY,
    volunteer_id  TEXT NOT NULL REFERENCES help_volunteers(id) ON DELETE CASCADE,
    question_id   TEXT REFERENCES help_kind_questions(id) ON DELETE SET NULL,
    prompt        TEXT NOT NULL,
    answer        TEXT NOT NULL DEFAULT '',
    position      INTEGER NOT NULL DEFAULT 0,
    updated_at    TEXT NOT NULL
);

CREATE INDEX idx_help_volunteer_answers_volunteer ON help_volunteer_answers(volunteer_id, position);

-- A recipient: the person a help request is for. May have no account: the
-- patch then holds their name and one way to reach them, entered by
-- themselves on the patch's help page or by a coordinator for somebody who
-- phoned (entered_by). user_id is set when a signed-in person asks for
-- themselves. erased_at marks a row whose name and contact were emptied.
CREATE TABLE help_recipients (
    id          TEXT PRIMARY KEY,
    node_id     TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    user_id     TEXT REFERENCES users(id),
    name        TEXT NOT NULL DEFAULT '',
    -- One way to reach them, as plain text.
    contact     TEXT NOT NULL DEFAULT '',
    entered_by  TEXT REFERENCES users(id),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    erased_at   TEXT
);

CREATE INDEX idx_help_recipients_node ON help_recipients(node_id);
CREATE INDEX idx_help_recipients_user ON help_recipients(user_id);

-- A help request: something a person asks a patch to do for them. Read by
-- the coordinators of its kind and area, the patch's admins and the
-- volunteer who accepted it, and by nobody else.
--
-- recurs = 1 is a request for help that comes round again, asked once for
-- the season and answered by a match (state 'matched' while one stands);
-- recurs = 0 is a single request, which moves received, open, accepted,
-- given, confirmed, or ends declined or withdrawn. 'ended' is a recurring
-- request whose season is over. area_id NULL is "Not sure", or a patch with
-- no areas.
--
-- status_token_hash is the hash of the private link the recipient follows
-- their request on. volunteer_id is who accepted a single request or was
-- assigned it (assigned_by). from_occasion_id and from_match_id mark a
-- single request made when a matched volunteer could not come; they are
-- plain columns with no foreign key, since a cascade from those tables is
-- not wanted. erased_at marks a request whose personal columns were emptied.
CREATE TABLE help_requests (
    id                 TEXT PRIMARY KEY,
    node_id            TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    kind_id            TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE RESTRICT,
    area_id            TEXT REFERENCES help_areas(id) ON DELETE SET NULL,
    recipient_id       TEXT NOT NULL REFERENCES help_recipients(id) ON DELETE RESTRICT,
    recurs             INTEGER NOT NULL DEFAULT 0,
    description        TEXT NOT NULL DEFAULT '',
    address            TEXT NOT NULL DEFAULT '',
    wanted_at          TEXT,
    state              TEXT NOT NULL DEFAULT 'received'
                       CHECK (state IN ('received', 'open', 'accepted', 'given', 'confirmed',
                                        'matched', 'ended', 'declined', 'withdrawn')),
    status_token_hash  TEXT UNIQUE,
    entered_by         TEXT REFERENCES users(id),
    reviewed_by        TEXT REFERENCES users(id),
    reviewed_at        TEXT,
    volunteer_id       TEXT REFERENCES users(id),
    assigned_by        TEXT REFERENCES users(id),
    accepted_at        TEXT,
    given_at           TEXT,
    confirmed_at       TEXT,
    declined_message   TEXT NOT NULL DEFAULT '',
    closed_at          TEXT,
    erased_at          TEXT,
    from_occasion_id   TEXT,
    from_match_id      TEXT,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);

CREATE INDEX idx_help_requests_node_state ON help_requests(node_id, state);
CREATE INDEX idx_help_requests_kind_area_state ON help_requests(kind_id, area_id, state);
CREATE INDEX idx_help_requests_recipient ON help_requests(recipient_id);

-- A match: a standing arrangement between one recipient and one volunteer
-- for one kind of help, made by hand by a coordinator of the recipient's
-- area (decision 6). It hangs off the recurring request it answers. It
-- stands until ended_at, and ended_reason says which of the four ways it
-- ended: the season, the recipient stepping back, the volunteer stepping
-- back, or the coordinator making another.
CREATE TABLE help_matches (
    id            TEXT PRIMARY KEY,
    request_id    TEXT NOT NULL REFERENCES help_requests(id) ON DELETE CASCADE,
    kind_id       TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE RESTRICT,
    volunteer_id  TEXT NOT NULL REFERENCES users(id),
    made_by       TEXT NOT NULL REFERENCES users(id),
    made_at       TEXT NOT NULL,
    ended_at      TEXT,
    ended_by      TEXT REFERENCES users(id),
    ended_reason  TEXT CHECK (ended_reason IS NULL
                              OR ended_reason IN ('season', 'recipient', 'volunteer', 'coordinator'))
);

-- A request has at most one standing match.
CREATE UNIQUE INDEX idx_help_matches_standing
    ON help_matches(request_id) WHERE ended_at IS NULL;
CREATE INDEX idx_help_matches_volunteer_standing
    ON help_matches(volunteer_id) WHERE ended_at IS NULL;

-- An occasion: one time a kind of help with matches is needed, a snowfall.
-- Declared by a person and nothing else (decision 7), for every area
-- (all_areas = 1) or the ones in help_occasion_areas, with a time to be
-- done by.
CREATE TABLE help_occasions (
    id           TEXT PRIMARY KEY,
    node_id      TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    kind_id      TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE CASCADE,
    all_areas    INTEGER NOT NULL DEFAULT 0,
    declared_by  TEXT NOT NULL REFERENCES users(id),
    declared_at  TEXT NOT NULL,
    -- The time to be done by.
    done_by      TEXT NOT NULL,
    created_at   TEXT NOT NULL
);

CREATE INDEX idx_help_occasions_kind ON help_occasions(kind_id, declared_at);

CREATE TABLE help_occasion_areas (
    occasion_id  TEXT NOT NULL REFERENCES help_occasions(id) ON DELETE CASCADE,
    area_id      TEXT NOT NULL REFERENCES help_areas(id) ON DELETE CASCADE,
    PRIMARY KEY (occasion_id, area_id)
);

-- Each match an occasion calls on, and where it stands: waiting, cleared
-- (marked by the volunteer, and recipient_confirmed_at once the recipient
-- confirms), handed back by a volunteer who cannot come, or marked by the
-- recipient as nobody having come.
CREATE TABLE help_occasion_matches (
    occasion_id             TEXT NOT NULL REFERENCES help_occasions(id) ON DELETE CASCADE,
    match_id                TEXT NOT NULL REFERENCES help_matches(id) ON DELETE CASCADE,
    state                   TEXT NOT NULL DEFAULT 'waiting'
                            CHECK (state IN ('waiting', 'cleared', 'handed_back', 'nobody_came')),
    marked_by               TEXT REFERENCES users(id),
    marked_at               TEXT,
    recipient_confirmed_at  TEXT,
    PRIMARY KEY (occasion_id, match_id)
);

CREATE INDEX idx_help_occasion_matches_match ON help_occasion_matches(match_id);

-- A volunteer must be an active member or admin of the patch, so their
-- standing for its kinds of help ends with the membership, by the rule and
-- for the reasons memberships_help_coordinator_ends gives: many ways out of
-- a patch, and a row left behind would come back to life on rejoining. The
-- volunteer rows go (their areas and answers by cascade), and the matches
-- they stand in end as the volunteer stepping back. Those matches' recipients
-- then wait for a new match, which their coordinator sees.
CREATE TRIGGER memberships_help_volunteer_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN NEW.status <> 'active' OR NEW.role NOT IN ('member', 'admin')
BEGIN
  DELETE FROM help_volunteers
   WHERE user_id = NEW.user_id
     AND kind_id IN (SELECT id FROM help_kinds WHERE node_id = NEW.node_id);
  UPDATE help_matches
     SET ended_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'),
         ended_reason = 'volunteer'
   WHERE volunteer_id = NEW.user_id
     AND ended_at IS NULL
     AND kind_id IN (SELECT id FROM help_kinds WHERE node_id = NEW.node_id);
END;

CREATE TRIGGER memberships_help_volunteer_ends_on_delete
AFTER DELETE ON memberships
FOR EACH ROW
BEGIN
  DELETE FROM help_volunteers
   WHERE user_id = OLD.user_id
     AND kind_id IN (SELECT id FROM help_kinds WHERE node_id = OLD.node_id);
  UPDATE help_matches
     SET ended_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'),
         ended_reason = 'volunteer'
   WHERE volunteer_id = OLD.user_id
     AND ended_at IS NULL
     AND kind_id IN (SELECT id FROM help_kinds WHERE node_id = OLD.node_id);
END;
