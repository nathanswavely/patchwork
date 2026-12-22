package handler

import (
	"database/sql"
	"errors"
	"log"
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// Who may read a patch's help setup, and who may change it
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 1 and 3).
//
// The room is the patch's active admins and anyone holding a coordinator
// grant on one of its kinds of help. Nobody else: not the patch's other
// members, not followers, and not an instance admin holding no role there.
// Everyone outside it gets one 404, as on the noticeboard (docs/adr/081),
// and an unknown patch gets the same one.
//
// Changing the setup is the patch's admins'. A coordinator is a grant on a
// kind and carries no power over the patch's settings, so inside the room a
// coordinator who is not an admin is refused with a 403.

// helpCoordinatorOf reports whether the person holds a coordinator grant on
// any kind of help of this patch. The membership is asked for as well as the
// grant: the triggers in the migration end a grant with its membership, and
// this does not rely on them having run.
func helpCoordinatorOf(db *database.DB, userID, nodeID string) bool {
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM help_kind_coordinators c
		   JOIN help_kinds k ON k.id = c.kind_id
		   JOIN memberships m ON m.user_id = c.user_id AND m.node_id = k.node_id
		  WHERE c.user_id = ? AND k.node_id = ?
		    AND m.status = 'active' AND m.role IN ('member','admin')`,
		userID, nodeID,
	).Scan(&n); err != nil {
		// A failed read denies: nobody is let into a room on a guess.
		log.Printf("help coordinator check: %v", err)
		return false
	}
	return n > 0
}

// helpRoom resolves the slug and checks the caller is in the room. It
// returns the patch's id and whether the caller manages the setup (is an
// active admin of the patch), or writes the 404 and returns false.
func helpRoom(db *database.DB, w http.ResponseWriter, user *model.User, slug string) (nodeID string, manages bool, ok bool) {
	nodeID = NodeIDFromSlug(db, slug)
	if nodeID != "" && user != nil {
		if userHasNodeRole(db, user.ID, nodeID, "admin") {
			return nodeID, true, true
		}
		if helpCoordinatorOf(db, user.ID, nodeID) {
			return nodeID, false, true
		}
	}
	http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
	return "", false, false
}

// helpManager is helpRoom for a route that changes the setup: the same 404
// outside the room, and a 403 for a coordinator who is not an admin.
func helpManager(db *database.DB, w http.ResponseWriter, user *model.User, slug string) (string, bool) {
	nodeID, manages, ok := helpRoom(db, w, user, slug)
	if !ok {
		return "", false
	}
	if !manages {
		http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
		return "", false
	}
	return nodeID, true
}

// helpGrantable returns who may be given a coordinator grant in a patch:
// its active admins and members, and nobody else. It lives here and not
// beside the handler that asks it because a grant is a way into the room,
// so who may hold one is part of who is in it. The two triggers on
// memberships end a grant by the same test.
func helpGrantable(q sqlExecutor, nodeID string) (map[string]bool, error) {
	return idsOf(q,
		`SELECT user_id FROM memberships
		  WHERE node_id = ? AND status = 'active' AND role IN ('member','admin')`, nodeID)
}

// The three questions the rest of help requests asks about one person and
// one kind of help. They take an sqlExecutor so a handler can ask inside its
// transaction, and they return the error rather than denying on it, so a
// caller can tell a refusal from a failed read; a caller that cannot use the
// error denies.
//
// Each asks for the membership as well as the grant, as helpCoordinatorOf
// does: the triggers end a coordinator's grant and a volunteer's rows with
// the membership, and these do not rely on them having run.

// helpCoversSQL is the one statement of who covers an area of a kind of help:
// an active admin of the kind's patch, or whoever helpGrantCoversSQL names. A
// NULL area ("Not sure", or a patch that keeps no areas) is covered only by an
// admin or a grant on every area
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decisions 2 and 3).
//
// userExpr, kindExpr and areaExpr are SQL for the person's, the kind's and
// the area's ids as the surrounding query names them: a column, or `?`
// where the caller binds it (in the order they appear: kind, user, then
// helpGrantCoversSQL's user, kind, area). helpCoversArea asks it of one
// row and the volunteers list asks it of every row, so the two cannot
// disagree.
func helpCoversSQL(userExpr, kindExpr, areaExpr string) string {
	return `(EXISTS (
		          SELECT 1 FROM help_kinds hck
		            JOIN memberships hcm ON hcm.node_id = hck.node_id
		           WHERE hck.id = ` + kindExpr + ` AND hcm.user_id = ` + userExpr + `
		             AND hcm.status = 'active' AND hcm.role = 'admin')
		     OR ` + helpGrantCoversSQL(userExpr, kindExpr, areaExpr) + `)`
}

// helpGrantCoversSQL is the coordinator's half of helpCoversSQL: an active
// member or admin of the kind's patch holding a grant on the kind that covers
// every area or names this one. It is who hears of an ask to volunteer,
// before the patch's admins do.
func helpGrantCoversSQL(userExpr, kindExpr, areaExpr string) string {
	return `EXISTS (
		          SELECT 1 FROM help_kind_coordinators hcc
		            JOIN help_kinds hck2 ON hck2.id = hcc.kind_id
		            JOIN memberships hcm2 ON hcm2.user_id = hcc.user_id AND hcm2.node_id = hck2.node_id
		           WHERE hcc.user_id = ` + userExpr + ` AND hcc.kind_id = ` + kindExpr + `
		             AND hcm2.status = 'active' AND hcm2.role IN ('member','admin')
		             AND (hcc.all_areas = 1 OR EXISTS (
		                   SELECT 1 FROM help_coordinator_areas hca
		                    WHERE hca.kind_id = hcc.kind_id AND hca.user_id = hcc.user_id
		                      AND hca.area_id = ` + areaExpr + `)))`
}

// helpCoversArea reports whether the person may coordinate one area of one
// kind of help, by helpCoversSQL. A nil area is "Not sure", or a patch that
// keeps no areas.
func helpCoversArea(q sqlExecutor, userID, kindID string, areaID *string) (bool, error) {
	var area any
	if areaID != nil {
		area = *areaID
	}
	var covers bool
	err := q.QueryRow(`SELECT `+helpCoversSQL("?", "?", "?"),
		kindID, userID, userID, kindID, area,
	).Scan(&covers)
	return covers, err
}

// helpCoordinatedKinds returns the ids of the kinds of help the person may
// coordinate in a patch, for a list query to filter by. An active admin of
// the patch coordinates every kind, and the bool says so, so a caller can
// skip the filter. A coordinator's kinds are returned whatever areas their
// grant names; which rows of a kind they read is helpCoversArea's.
func helpCoordinatedKinds(q sqlExecutor, userID, nodeID string) ([]string, bool, error) {
	var admin bool
	if err := q.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM memberships
		                 WHERE user_id = ? AND node_id = ?
		                   AND status = 'active' AND role = 'admin')`,
		userID, nodeID,
	).Scan(&admin); err != nil {
		return nil, false, err
	}
	query := `SELECT c.kind_id FROM help_kind_coordinators c
		   JOIN help_kinds k ON k.id = c.kind_id
		   JOIN memberships m ON m.user_id = c.user_id AND m.node_id = k.node_id
		  WHERE c.user_id = ? AND k.node_id = ?
		    AND m.status = 'active' AND m.role IN ('member','admin')
		  ORDER BY k.position, k.id`
	args := []any{userID, nodeID}
	if admin {
		query = `SELECT id FROM help_kinds WHERE node_id = ? ORDER BY position, id`
		args = []any{nodeID}
	}
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	kinds := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, false, err
		}
		kinds = append(kinds, id)
	}
	return kinds, admin, rows.Err()
}

// helpIsActiveVolunteer reports whether the person volunteers for one kind
// of help in one area now: an active member or admin of the patch, not
// paused, and approved for that area (decision 4). A nil area matches the
// row with no area, an approval given while the patch kept no areas, and
// nothing else; a named area never matches that row, because the person was
// never approved for that area.
//
// It does not ask whether the kind takes asks. Switching asking off, or the
// kind off, closes the door and not the roster: an approved volunteer of a
// kind that no longer takes asks is still a volunteer for it, and the
// volunteers list says the same (helpQueueShowsSQL lists them as approved).
func helpIsActiveVolunteer(q sqlExecutor, userID, kindID string, areaID *string) (bool, error) {
	var area any
	if areaID != nil {
		area = *areaID
	}
	var active bool
	err := q.QueryRow(
		`SELECT EXISTS (
		          SELECT 1 FROM help_volunteers v
		            JOIN help_kinds k ON k.id = v.kind_id
		            JOIN memberships m ON m.user_id = v.user_id AND m.node_id = k.node_id
		            JOIN help_volunteer_areas va ON va.volunteer_id = v.id
		           WHERE v.kind_id = ? AND v.user_id = ? AND v.paused_at IS NULL
		             AND m.status = 'active' AND m.role IN ('member','admin')
		             AND va.status = 'active'
		             AND va.area_id IS ?)`,
		kindID, userID, area,
	).Scan(&active)
	return active, err
}

// Who answers an ask to volunteer, and what a yes does
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4). The queue (help_volunteer_queue.go) asks these and decides
// nothing itself, so a change to who may say yes, or to what a yes admits,
// is made here, in a file a person reads before it merges.

var (
	// errHelpOwnAsk refuses a coordinator answering their own ask.
	errHelpOwnAsk = errors.New("answering your own ask")
	// errHelpKindClosed refuses a yes on a kind that is switched off or no
	// longer takes asks, or on a patch that is not active.
	errHelpKindClosed = errors.New("kind not taking volunteers")
	// errHelpAccountClosed refuses a yes to a suspended or deleted account.
	errHelpAccountClosed = errors.New("account suspended or deleted")
	// errHelpPatchMoved refuses an admission on a patch that has moved.
	errHelpPatchMoved = errors.New("patch has moved")
)

// helpKindTakesAsksSQL is the one statement of whether a kind of help takes
// asks to volunteer: switched on, and set to take them. alias names
// help_kinds in the surrounding query. The door on the patch's page, the
// kinds a person may ask for, the PUT, the queue and a yes all read it.
func helpKindTakesAsksSQL(alias string) string {
	return "(" + alias + ".active = 1 AND " + alias + ".volunteers_ask = 1)"
}

// helpAskerReachableSQL is whether the person who asked is one a yes could
// reach: an account that is neither suspended nor deleted, and not banned
// from the patch. userAlias names their users row and nodeExpr the patch.
// An interim ban keeps the ask (the migration's trigger) and hides it here
// until the vote settles.
func helpAskerReachableSQL(userAlias, nodeExpr string) string {
	return `(` + userAlias + `.deleted_at IS NULL AND ` + userAlias + `.suspended_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM memberships hbm
		                 WHERE hbm.user_id = ` + userAlias + `.id AND hbm.node_id = ` + nodeExpr + `
		                   AND hbm.status = 'banned'))`
}

// helpQueueShowsSQL is which areas of which asks the volunteers list shows a
// person: the ones they cover (helpCoversSQL), from somebody a yes could
// reach, and either of a kind that takes asks or already approved. A kind
// that stops taking asks keeps its approved volunteers in the list, as
// helpIsActiveVolunteer keeps them volunteers, and its waiting asks leave
// it, since nobody may say yes to them. The surrounding query names the
// ask's rows va, v, k and u, as helpVolunteerFrom does; userExpr is bound
// twice.
func helpQueueShowsSQL(userExpr string) string {
	return helpCoversSQL(userExpr, "v.kind_id", "va.area_id") +
		` AND (` + helpKindTakesAsksSQL("k") + ` OR va.status = 'active')` +
		` AND ` + helpAskerReachableSQL("u", "k.node_id")
}

// helpAnswerTarget is one area of one ask, as the gate needs it.
type helpAnswerTarget struct {
	NodeID, KindID, AskerID string
	AreaID                  *string
}

// helpMayAnswer reports whether the person may answer this area of this
// ask: they cover it (helpCoversArea). An area they do not cover is false,
// which the caller makes the same 404 as a row that does not exist. Covering
// it, they may still not answer their own ask unless they are an admin of
// the patch: that is errHelpOwnAsk, with covers true, so the caller can say
// why.
func helpMayAnswer(q sqlExecutor, userID string, t helpAnswerTarget) (bool, error) {
	covers, err := helpCoversArea(q, userID, t.KindID, t.AreaID)
	if err != nil || !covers {
		return false, err
	}
	if t.AskerID != userID {
		return true, nil
	}
	var admin bool
	if err := q.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM memberships WHERE user_id = ? AND node_id = ?
		                   AND status = 'active' AND role = 'admin')`,
		userID, t.NodeID,
	).Scan(&admin); err != nil {
		return false, err
	}
	if !admin {
		return true, errHelpOwnAsk
	}
	return true, nil
}

// helpApprovalAdmits decides, inside the answer's transaction, whether a yes
// may be given to this area, and whether giving it makes the person a
// member. It is the one place that says what a coordinator's yes admits: a
// person who is not an active member or admin is admitted by it, with no
// admin asked (decision 4, "the yes carries membership"). Making that need a
// patch admin is a change to this function alone.
//
// A yes is refused on a kind that no longer takes asks or a patch that is
// not active (errHelpKindClosed), to an account that is suspended or deleted
// (errHelpAccountClosed), and, where it would admit, on a patch that has
// moved (errHelpPatchMoved). A ban is refused by admitHelpVolunteerTx, which
// reads the row it writes.
func helpApprovalAdmits(q sqlExecutor, t helpAnswerTarget) (bool, error) {
	var open bool
	var status, moved string
	if err := q.QueryRow(
		`SELECT `+helpKindTakesAsksSQL("k")+`, n.status, COALESCE(n.moved_to, '')
		   FROM help_kinds k JOIN nodes n ON n.id = k.node_id
		  WHERE k.id = ? AND k.node_id = ?`, t.KindID, t.NodeID,
	).Scan(&open, &status, &moved); err != nil {
		return false, err
	}
	if !open || status != "active" {
		return false, errHelpKindClosed
	}
	var gone bool
	if err := q.QueryRow(
		`SELECT deleted_at IS NOT NULL OR suspended_at IS NOT NULL FROM users WHERE id = ?`, t.AskerID,
	).Scan(&gone); err != nil {
		return false, err
	}
	if gone {
		return false, errHelpAccountClosed
	}
	var member bool
	if err := q.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM memberships WHERE user_id = ? AND node_id = ?
		                   AND status = 'active' AND role IN ('member','admin'))`,
		t.AskerID, t.NodeID,
	).Scan(&member); err != nil {
		return false, err
	}
	if member {
		return false, nil
	}
	if moved != "" {
		return false, errHelpPatchMoved
	}
	return true, nil
}

// Who may ask a patch for help, and who may read a help request and how much
// of it (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 1, 6 and 9). Every handler for help requests asks these and
// decides nothing itself: a change to who reads a request, or to what one of
// them is shown, is made here, in a file a person reads before it merges.

// The asks_from values a kind of help may hold. 'anyone' arrives with the
// public help page; until then it is refused here, and nowhere else.
var helpAsksFromValues = map[string]bool{"nobody": true, "members": true}

// validHelpAsksFrom reports whether a kind of help may hold this asks_from.
func validHelpAsksFrom(s string) bool { return helpAsksFromValues[s] }

// helpKindTakesRequestsSQL is the one statement of whether a kind of help
// takes requests from the people its asks_from names: switched on, and
// asking someone. alias names help_kinds in the surrounding query.
func helpKindTakesRequestsSQL(alias string) string {
	return "(" + alias + ".active = 1 AND " + alias + ".asks_from <> 'nobody')"
}

// helpMayAskFor reports whether the person may ask this kind of help for
// help for themselves: an active member or admin of the kind's patch, which
// is active and not removed, and a kind that takes requests from members.
func helpMayAskFor(q sqlExecutor, userID, kindID string) (bool, error) {
	var may bool
	err := q.QueryRow(
		`SELECT EXISTS (
		          SELECT 1 FROM help_kinds k
		            JOIN nodes n ON n.id = k.node_id
		            JOIN memberships m ON m.node_id = k.node_id AND m.user_id = ?
		           WHERE k.id = ? AND `+helpKindTakesRequestsSQL("k")+`
		             AND k.asks_from IN ('members')
		             AND n.status = 'active' AND n.removed_at IS NULL
		             AND m.status = 'active' AND m.role IN ('member','admin'))`,
		userID, kindID,
	).Scan(&may)
	return may, err
}

// The views of a help request, from nothing to everything.
const (
	// helpViewNone: the request does not exist for this person (a 404).
	helpViewNone = "none"
	// helpViewOwn: the person it is for. Everything about their own request
	// and the names of whoever accepted it.
	helpViewOwn = "own"
	// helpViewOffered: a volunteer assigned to it who has not accepted. The
	// kind, the time, the description, the area's name and how many hands,
	// and never the recipient's name, contact or address (decision 9).
	helpViewOffered = "offered"
	// helpViewHelping: a volunteer who accepted and has not yet said the
	// help was given, on a request still open or waiting to be confirmed.
	// Everything they need to go: the address, and who it is for.
	helpViewHelping = "helping"
	// helpViewHelped: a volunteer who said they gave the help, or who is on
	// a request that has closed. What offered reads, and their own place on
	// it: they need the address and the person's name no longer, so they
	// are not held by them (decision 9, decision 17).
	helpViewHelped = "helped"
	// helpViewCoordinating: an admin of the patch, or a coordinator whose
	// grant covers the request's kind and area. Everything.
	helpViewCoordinating = "coordinating"
)

// helpRequestFromSQL is the FROM every read of help requests shares, with
// the aliases helpRequestViewSQL names: the request r, its recipient hr, its
// patch hn, and hme, a one-row table holding the viewer's id, which is the
// first parameter the query binds. Binding the viewer once, there, keeps the
// many places the view asks for them from drifting apart. The recipient is a
// LEFT JOIN: the patch's own request has none, and every column of hr is
// then NULL, which each leg reads as a person with no account.
const helpRequestFromSQL = ` FROM help_requests r
	   CROSS JOIN (SELECT ? AS id) hme
	   LEFT JOIN help_recipients hr ON hr.id = r.recipient_id
	   JOIN nodes hn ON hn.id = r.node_id`

// helpActiveIn is whether the person is an active member or admin of the
// patch, with an account that is neither suspended nor deleted.
func helpActiveIn(userExpr, nodeExpr string) string {
	return `(EXISTS (SELECT 1 FROM memberships ham JOIN users hau ON hau.id = ham.user_id
		           WHERE ham.user_id = ` + userExpr + ` AND ham.node_id = ` + nodeExpr + `
		             AND ham.status = 'active' AND ham.role IN ('member','admin')
		             AND hau.deleted_at IS NULL AND hau.suspended_at IS NULL))`
}

// helpRecipientReachableSQL is whether the person a request is for is one
// the patch may still be shown: nobody with no account, or an account that is
// neither suspended nor deleted and not banned from the patch. A request for
// somebody who is not is shown to nobody but, where they may read it, them,
// and the hourly sweep withdraws it unless an interim ban is all that hides
// it (helpUnservableSQL).
func helpRecipientReachableSQL() string {
	return `(hr.user_id IS NULL OR EXISTS (SELECT 1 FROM users hru WHERE hru.id = hr.user_id AND ` +
		helpAskerReachableSQL("hru", "r.node_id") + `))`
}

// helpUnservableSQL is the one statement of a request the patch can no
// longer serve, which the hourly sweep withdraws (SweepHelpRequests): its
// patch is removed or no longer open, or the person it is for has an account
// that is deleted or suspended, or is banned from the patch. A ban held while
// the members vote on a removal (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md)
// hides the request (helpRecipientReachableSQL) and does not end it, since a
// vote that fails puts the person back as they were. The surrounding query
// names the request r, its recipient hr and its patch hn.
func helpUnservableSQL() string {
	return `(hn.removed_at IS NOT NULL OR hn.status NOT IN ('active','unclaimed')
		OR EXISTS (SELECT 1 FROM users hsu WHERE hsu.id = hr.user_id
		            AND (hsu.deleted_at IS NOT NULL OR hsu.suspended_at IS NOT NULL))
		OR EXISTS (SELECT 1 FROM memberships hsm
		            WHERE hsm.user_id = hr.user_id AND hsm.node_id = r.node_id AND hsm.status = 'banned'
		              AND NOT EXISTS (SELECT 1 FROM proposals hsp
		                               WHERE hsp.node_id = r.node_id AND hsp.target_user_id = hr.user_id
		                                 AND hsp.removal IS NOT NULL AND hsp.interim_ban = 1 AND hsp.status = 'open')))`
}

// helpBlockedApartSQL is whether the person a request is for and a volunteer
// have blocked one another, either way. Such a volunteer is never a candidate
// for that request and cannot be put on it or accept it, and the coordinator
// is told nothing about why: they are simply not listed, and naming them is
// refused in the sentence every other ineligible person gets.
//
// This narrows docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md,
// which holds that a block changes the blocker's own page and never the
// room, for this one surface: what a request releases to the volunteer who
// accepts it is a person's name, how to reach them and where they live, and
// a block is the plainest thing a person can say about who should not have
// those. It still changes nothing anywhere else, and nobody is told of it.
// recipientExpr and userExpr are SQL for the two people's ids.
func helpBlockedApartSQL(recipientExpr, userExpr string) string {
	return `(EXISTS (SELECT 1 FROM blocked_people hbp
		         WHERE (hbp.blocker_id = ` + recipientExpr + ` AND hbp.blocked_id = ` + userExpr + `)
		            OR (hbp.blocker_id = ` + userExpr + ` AND hbp.blocked_id = ` + recipientExpr + `)))`
}

// helpRequestViewSQL is the one statement of how much of a request the
// viewer (hme.id) may read, as one of the help view words. The surrounding
// query reads from helpRequestFromSQL. In order:
//
//   - a request of a patch that is removed or not open is nobody's;
//   - an active admin of the patch coordinates every request, their own too;
//   - the person it is for reads it as their own, unless they are banned from
//     the patch, and that comes before a coordinator's grant: nobody
//     coordinates their own request but a patch admin;
//   - a coordinator whose grant covers the kind and the area (helpCoversSQL);
//   - a volunteer on it who said they gave the help, or whose request has
//     closed, reads it as helped: no address and no name;
//   - a volunteer on it who accepted, then one assigned who has not, each
//     only while an active member or admin.
//
// Every leg but the recipient's own asks for an active membership, and every
// leg but the recipient's own asks that the recipient is still reachable: a
// request for somebody banned or suspended is read by nobody, an accepted
// volunteer included, until the sweep withdraws it.
func helpRequestViewSQL() string {
	return `(CASE
		WHEN hn.removed_at IS NOT NULL OR hn.status NOT IN ('active','unclaimed') THEN 'none'
		WHEN EXISTS (SELECT 1 FROM memberships hvm WHERE hvm.user_id = hme.id AND hvm.node_id = r.node_id
		               AND hvm.status = 'active' AND hvm.role = 'admin')
		     AND ` + helpRecipientReachableSQL() + ` THEN 'coordinating'
		WHEN hr.user_id = hme.id AND NOT EXISTS (
		       SELECT 1 FROM memberships hob WHERE hob.user_id = hme.id AND hob.node_id = r.node_id
		          AND hob.status = 'banned') THEN 'own'
		WHEN ` + helpCoversSQL("hme.id", "r.kind_id", "r.area_id") + `
		     AND ` + helpRecipientReachableSQL() + ` THEN 'coordinating'
		WHEN NOT ` + helpActiveIn("hme.id", "r.node_id") + ` OR NOT ` + helpRecipientReachableSQL() + ` THEN 'none'
		WHEN EXISTS (SELECT 1 FROM help_request_helpers hvh WHERE hvh.request_id = r.id AND hvh.user_id = hme.id
		               AND hvh.accepted_at IS NOT NULL
		               AND (hvh.given_at IS NOT NULL OR r.state IN ('confirmed','declined','withdrawn'))) THEN 'helped'
		WHEN EXISTS (SELECT 1 FROM help_request_helpers hvh WHERE hvh.request_id = r.id AND hvh.user_id = hme.id
		               AND hvh.accepted_at IS NOT NULL) THEN 'helping'
		WHEN EXISTS (SELECT 1 FROM help_request_helpers hvh WHERE hvh.request_id = r.id AND hvh.user_id = hme.id) THEN 'offered'
		ELSE 'none' END)`
}

// helpRequestAccess is what the gate says about one person and one request:
// the view, and the facts the acts on a request are decided by. Everything
// but Level is zero when Level is none.
type helpRequestAccess struct {
	Level  string
	NodeID string
	KindID string
	AreaID *string
	State  string
	// Recipient is whether the viewer is the person it is for, and
	// RecipientHasAccount whether that person has an account at all.
	Recipient           bool
	RecipientHasAccount bool
	// The viewer's own row on the request, if they are a volunteer on it.
	Assigned, Accepted, Given bool
}

// helpRequestView returns how much of one request the person may read. A
// request that does not exist, or that they may not read, is helpViewNone
// and no error.
func helpRequestView(q sqlExecutor, userID, requestID string) (helpRequestAccess, error) {
	var a helpRequestAccess
	var area sql.NullString
	err := q.QueryRow(
		`SELECT `+helpRequestViewSQL()+`, r.node_id, r.kind_id, r.area_id, r.state,
		        COALESCE(hr.user_id = hme.id, 0), hr.user_id IS NOT NULL,
		        hh.user_id IS NOT NULL, hh.accepted_at IS NOT NULL, hh.given_at IS NOT NULL`+
			helpRequestFromSQL+`
		   LEFT JOIN help_request_helpers hh ON hh.request_id = r.id AND hh.user_id = hme.id
		  WHERE r.id = ?`, userID, requestID,
	).Scan(&a.Level, &a.NodeID, &a.KindID, &area, &a.State,
		&a.Recipient, &a.RecipientHasAccount, &a.Assigned, &a.Accepted, &a.Given)
	if errors.Is(err, sql.ErrNoRows) {
		return helpRequestAccess{Level: helpViewNone}, nil
	}
	if err != nil {
		return helpRequestAccess{Level: helpViewNone}, err
	}
	if a.Level == helpViewNone {
		return helpRequestAccess{Level: helpViewNone}, nil
	}
	if area.Valid {
		a.AreaID = &area.String
	}
	return a, nil
}

// What each act on a request asks of the gate. A request in the wrong state
// for the act is the act's own 409; these say only who.

// mayCoordinate: reviewing, assigning and declining a request.
func (a helpRequestAccess) mayCoordinate() bool { return a.Level == helpViewCoordinating }

// mayAnswerOffer: accepting or turning down an assignment, by the person
// assigned. Turning one down is open to a volunteer who accepted too, until
// they have given the help: somebody who can no longer come has to be able
// to say so.
func (a helpRequestAccess) mayAnswerOffer() bool {
	return a.Level != helpViewNone && !a.Recipient && a.Assigned && !a.Given
}

// mayMarkGiven: saying the help was given, by a volunteer who accepted.
func (a helpRequestAccess) mayMarkGiven() bool {
	return a.Level != helpViewNone && a.Assigned && a.Accepted && !a.Given
}

// mayConfirm: saying the help was done, or that it was not, by the person
// it was for, or by whoever coordinates it where that person has no account
// to say it with. A coordinator never says it for a member, who can say it
// themselves, and nobody who is on the request as a volunteer says it about
// help they were part of: one coordinator must not be able to take a request
// down, help on it and close it on their own word. A request nobody confirms
// closes by itself after helpGivenConfirmAfter.
func (a helpRequestAccess) mayConfirm() bool {
	if a.Level == helpViewNone || a.Assigned {
		return false
	}
	return a.Recipient || (a.Level == helpViewCoordinating && !a.RecipientHasAccount)
}

// mayWithdraw: taking a request back, by the person it is for, or by whoever
// coordinates it when that person has no account to do it with. A member's
// request is theirs to withdraw; a coordinator who will not serve it
// declines it instead.
func (a helpRequestAccess) mayWithdraw() bool {
	return a.Recipient || (a.Level == helpViewCoordinating && !a.RecipientHasAccount)
}

// helpMayHelpSQL is the one statement of who may be put on a request, and
// who may accept once put there: an account that is neither suspended nor
// deleted, an active member or admin of the patch, volunteering for the kind
// and not paused, and approved for the request's area. A request with no area
// in a patch that keeps areas ("Not sure") may take a volunteer approved for
// any of them, since the coordinators of every area are the ones reading it.
// In a patch that keeps no areas the approval is the row with no area, as
// helpIsActiveVolunteer reads it. userExpr, kindExpr, areaExpr and nodeExpr
// are SQL as the surrounding query names them.
func helpMayHelpSQL(userExpr, kindExpr, areaExpr, nodeExpr string) string {
	return `(EXISTS (
		          SELECT 1 FROM help_volunteers hpv
		            JOIN help_volunteer_areas hpa ON hpa.volunteer_id = hpv.id
		            JOIN users hpu ON hpu.id = hpv.user_id
		            JOIN memberships hpm ON hpm.user_id = hpv.user_id AND hpm.node_id = ` + nodeExpr + `
		           WHERE hpv.kind_id = ` + kindExpr + ` AND hpv.user_id = ` + userExpr + `
		             AND hpv.paused_at IS NULL AND hpa.status = 'active'
		             AND hpu.deleted_at IS NULL AND hpu.suspended_at IS NULL
		             AND hpm.status = 'active' AND hpm.role IN ('member','admin')
		             AND (hpa.area_id IS ` + areaExpr + `
		                  OR (` + areaExpr + ` IS NULL AND hpa.area_id IS NOT NULL))))`
}

// helpStillApprovedSQL is whether a volunteer on a request is still
// approved for its kind in its area, the half of helpMayHelpSQL that a
// volunteer's own pause does not touch: a request with no area takes an
// approval for any area, as there. A volunteer for whom it no longer holds
// is taken off the request (helpDropUnapprovedTx). userExpr, kindExpr and
// areaExpr are SQL as the surrounding query names them.
func helpStillApprovedSQL(userExpr, kindExpr, areaExpr string) string {
	return `(EXISTS (
		          SELECT 1 FROM help_volunteers hsv
		            JOIN help_volunteer_areas hsa ON hsa.volunteer_id = hsv.id
		           WHERE hsv.kind_id = ` + kindExpr + ` AND hsv.user_id = ` + userExpr + `
		             AND hsa.status = 'active'
		             AND (hsa.area_id IS ` + areaExpr + `
		                  OR (` + areaExpr + ` IS NULL AND hsa.area_id IS NOT NULL))))`
}

// helpMayHelpOn reports whether the person may be put on this request, or
// accept it, by helpMayHelpSQL, is not the person it is for, and has not
// blocked them or been blocked by them (helpBlockedApartSQL).
func helpMayHelpOn(q sqlExecutor, userID, requestID string) (bool, error) {
	var may bool
	err := q.QueryRow(
		`SELECT `+helpMayHelpSQL("?", "r.kind_id", "r.area_id", "r.node_id")+`
		        AND COALESCE(hr.user_id <> ?, 1)
		        AND NOT `+helpBlockedApartSQL("hr.user_id", "?")+`
		   FROM help_requests r LEFT JOIN help_recipients hr ON hr.id = r.recipient_id
		  WHERE r.id = ?`, userID, userID, userID, userID, requestID,
	).Scan(&may)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return may, err
}
