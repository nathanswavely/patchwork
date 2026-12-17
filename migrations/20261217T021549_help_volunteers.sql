-- A person asks to volunteer for a kind of help, naming the areas they would
-- cover and answering the kind's questions, and a coordinator of each named
-- area answers for it
-- (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
-- decisions 4 and 5).
--
-- Help requests, matches and occasions are not here: each arrives with the
-- code that reads it (docs/adr/049).

-- Whether a kind of help takes volunteers by asking (decision 4: "a kind
-- may be set so that"). Off until a patch's admins turn it on, because a
-- yes to an ask carries membership, and a patch has to choose to open that
-- door before anybody can knock on it.
ALTER TABLE help_kinds ADD COLUMN volunteers_ask INTEGER NOT NULL DEFAULT 0;

-- One person's ask to volunteer for one kind of help. It carries no status
-- of its own: a volunteer is answered area by area (decision 4), so whether
-- they are approved, and where, is help_volunteer_areas. paused_at is the
-- volunteer stepping back for a while without losing what they were
-- approved for.
--
-- The person need not be a member when they ask. A follower or somebody
-- with no standing in the patch may ask, and a yes makes them a member by
-- the same answer. visible is the join sheet's listing choice, made when
-- they asked (docs/adr/2026-12-07-joining-says-where-you-are-listed.md) and
-- applied to the membership a yes makes; NULL is never stated, which is
-- what a join that did not say gets.
CREATE TABLE help_volunteers (
    id         TEXT PRIMARY KEY,
    kind_id    TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users(id),
    paused_at  TEXT,
    visible    INTEGER,
    UNIQUE (kind_id, user_id)
);

CREATE INDEX idx_help_volunteers_user ON help_volunteers(user_id);

-- The areas a volunteer named, each answered on its own by a coordinator of
-- that area: approved for one and still waiting on another. area_id NULL
-- means the patch kept no areas when the person asked, and is answered by a
-- coordinator who covers every area. An approved row with no area outlasts
-- the patch adding areas: it says the person was approved before there were
-- any. asked_at is when this area was last asked for, so an area declined
-- and named again waits from the day it was named again. answered_by is the
-- coordinator who answered, and is kept when that account is deleted (it
-- then names the tombstone). Whether an area was declined before is not
-- here but in help_volunteer_declines, because these rows are the asker's to
-- take away.
CREATE TABLE help_volunteer_areas (
    id            TEXT PRIMARY KEY,
    volunteer_id  TEXT NOT NULL REFERENCES help_volunteers(id) ON DELETE CASCADE,
    area_id       TEXT REFERENCES help_areas(id) ON DELETE CASCADE,
    status        TEXT NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'active', 'declined')),
    asked_at      TEXT NOT NULL,
    answered_by   TEXT REFERENCES users(id),
    answered_at   TEXT
);

CREATE UNIQUE INDEX idx_help_volunteer_areas_one
    ON help_volunteer_areas(volunteer_id, COALESCE(area_id, ''));
CREATE INDEX idx_help_volunteer_areas_area ON help_volunteer_areas(area_id, status);

-- A volunteer's answers to the kind's questions (decision 5), read by the
-- coordinators who answer the ask. prompt keeps the question as it was
-- asked, so an answer still reads after the patch rewrites or removes the
-- question.
CREATE TABLE help_volunteer_answers (
    id            TEXT PRIMARY KEY,
    volunteer_id  TEXT NOT NULL REFERENCES help_volunteers(id) ON DELETE CASCADE,
    question_id   TEXT REFERENCES help_kind_questions(id) ON DELETE SET NULL,
    prompt        TEXT NOT NULL,
    answer        TEXT NOT NULL,
    position      INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_help_volunteer_answers_volunteer ON help_volunteer_answers(volunteer_id, position);

-- The last time a coordinator declined a person for an area of a kind, or
-- ended their approval there. Nothing the person does removes it: not
-- leaving the area out of a save, not stepping back. It is what the 30-day
-- wait before asking again is read from, and what tells whoever answers a
-- new ask that the area was declined before. area_key is the area's id, or
-- '' where the patch keeps no areas. declined_by is the coordinator, and is
-- kept when that account is deleted (it then names the tombstone).
CREATE TABLE help_volunteer_declines (
    kind_id      TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE CASCADE,
    user_id      TEXT NOT NULL REFERENCES users(id),
    area_key     TEXT NOT NULL,
    declined_at  TEXT NOT NULL,
    declined_by  TEXT NOT NULL REFERENCES users(id),
    PRIMARY KEY (kind_id, user_id, area_key)
);

CREATE INDEX idx_help_volunteer_declines_user ON help_volunteer_declines(user_id);

-- When a recipient was last told that one person was waiting on a kind of
-- help, so one person rings one coordinator at most once a day for one kind,
-- however many areas they name and however often they take an area off and
-- put it back or step back and ask again. A row older than two days paces
-- nothing and the hourly sweep deletes it.
CREATE TABLE help_volunteer_rings (
    asker_id      TEXT NOT NULL REFERENCES users(id),
    recipient_id  TEXT NOT NULL REFERENCES users(id),
    kind_id       TEXT NOT NULL REFERENCES help_kinds(id) ON DELETE CASCADE,
    rung_at       TEXT NOT NULL,
    PRIMARY KEY (asker_id, recipient_id, kind_id)
);

-- A volunteer is a member or admin of the patch (CONTEXT.md "Volunteer"), so
-- their volunteering ends with the membership, by triggers and not a line in
-- each handler, for the reason memberships_help_coordinator_ends gives: many
-- ways out of a patch, and a row left behind would come back to life the
-- day the person rejoined.
--
-- Unlike a coordinator's grant, an ask to volunteer may be held by somebody
-- who is not a member yet: a follower, a person with a join request waiting,
-- an invitation, or no row at all. So these fire only on a transition OUT of
-- membership, from a row that was an active (or interim-banned) member or
-- admin, and never for a row that was not one. Writing to a follower's row,
-- deleting an invitation nobody took, or withdrawing a join request leaves
-- the person's waiting ask where it is.
--
-- Like the coordinator's grant and the patch name, volunteering is kept
-- through an interim ban
-- (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md):
-- the row goes to 'banned' while the members vote, and if the vote does not
-- carry the person is told they are "back as you were", which has to be
-- true of this too. Keeping the rows opens nothing meanwhile: an active
-- volunteer is one with an active membership as well (helpIsActiveVolunteer
-- asks for both), and a yes never admits a banned person. When the vote
-- carries, the proposal has already left 'open' by the time the ban or
-- removal is written, and this fires then. That write can leave the row
-- 'banned' as it was, which is why OLD.status may be 'banned'.
--
-- A ban is the one change that ends an ask whoever holds it: a follower
-- banned, or a person whose request or invitation was turned into a ban,
-- has an ask nobody may say yes to, and keeping it would only let it come
-- back to life the day the ban is lifted. The interim ban is the exception
-- here too.
CREATE TRIGGER memberships_help_volunteer_ends
AFTER UPDATE OF status, role ON memberships
FOR EACH ROW
WHEN (OLD.role IN ('member', 'admin') AND OLD.status IN ('active', 'banned')
      AND (NEW.role NOT IN ('member', 'admin')
           OR (NEW.status <> 'active'
               AND NOT (NEW.status = 'banned' AND EXISTS (
                     SELECT 1 FROM proposals p
                      WHERE p.node_id = NEW.node_id AND p.target_user_id = NEW.user_id
                        AND p.removal IS NOT NULL AND p.interim_ban = 1 AND p.status = 'open')))))
  OR (NEW.status = 'banned' AND OLD.status <> 'banned'
      AND NOT EXISTS (
            SELECT 1 FROM proposals p
             WHERE p.node_id = NEW.node_id AND p.target_user_id = NEW.user_id
               AND p.removal IS NOT NULL AND p.interim_ban = 1 AND p.status = 'open'))
BEGIN
  DELETE FROM help_volunteers
   WHERE user_id = NEW.user_id
     AND kind_id IN (SELECT id FROM help_kinds WHERE node_id = NEW.node_id);
END;

-- The same for a membership row deleted outright. Only a row that was a
-- membership: an invitation declined or taken back is deleted too
-- (endInvitation), and it was never a membership.
CREATE TRIGGER memberships_help_volunteer_ends_on_delete
AFTER DELETE ON memberships
FOR EACH ROW
WHEN OLD.role IN ('member', 'admin') AND OLD.status IN ('active', 'banned')
BEGIN
  DELETE FROM help_volunteers
   WHERE user_id = OLD.user_id
     AND kind_id IN (SELECT id FROM help_kinds WHERE node_id = OLD.node_id);
END;
