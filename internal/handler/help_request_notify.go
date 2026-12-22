package handler

import (
	"database/sql"
	"fmt"
	"log"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Who hears about a help request, and what they are told
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 9, 10 and 13). Every line here is a fixed sentence naming the
// kind of help, its area and the patch. None carries an address, a contact,
// the request's description or the name of the person it is for: a
// notification is read on a lock screen and in an inbox, and the gate that
// decides who may read those (helpRequestViewSQL) is on the page the link
// opens. Whether each type rings through a block or a quieted patch is said
// where the types are listed (internal/notifications).

// helpRequestFacts is what a notification about a request may say.
type helpRequestFacts struct {
	NodeID, Slug, PatchName string
	KindID, KindName        string
	AreaID                  *string
	AreaName                string
	// RecipientID is the person it is for, where they have an account.
	// ForPatch is the patch's own request, for nobody in particular.
	RecipientID string
	ForPatch    bool
}

func helpFactsOf(db *database.DB, requestID string) (helpRequestFacts, bool) {
	var f helpRequestFacts
	var areaID, areaName, recipient *string
	if err := db.QueryRow(
		`SELECT r.node_id, n.slug, n.name, r.kind_id, k.name, r.area_id, a.name, hr.user_id, r.recipient_id IS NULL
		   FROM help_requests r JOIN nodes n ON n.id = r.node_id JOIN help_kinds k ON k.id = r.kind_id
		   LEFT JOIN help_recipients hr ON hr.id = r.recipient_id
		   LEFT JOIN help_areas a ON a.id = r.area_id
		  WHERE r.id = ?`, requestID,
	).Scan(&f.NodeID, &f.Slug, &f.PatchName, &f.KindID, &f.KindName, &areaID, &areaName, &recipient, &f.ForPatch); err != nil {
		log.Printf("help request %s: facts: %v", requestID, err)
		return f, false
	}
	f.AreaID = areaID
	if areaName != nil {
		f.AreaName = *areaName
	}
	if recipient != nil {
		f.RecipientID = *recipient
	}
	return f, true
}

// where is "Rides in West End", or "Rides" with no area.
func (f helpRequestFacts) where() string {
	if f.AreaName == "" {
		return f.KindName
	}
	return f.KindName + " in " + f.AreaName
}

func (f helpRequestFacts) event(typ notifications.NotificationType, actorID, requestID, title, body, link string) notifications.Event {
	return notifications.Event{
		Type: typ, NodeID: f.NodeID, NodeSlug: f.Slug, NodeName: f.PatchName,
		ActorID: actorID, EntityID: requestID, Title: title, Body: body, Link: link,
	}
}

// The two pages a link opens: the coordinators' list, and a person's own
// requests and the ones they help on.
func helpRequestsLink(slug string) string { return weblink.LendAHandSection(slug, "requests") }
func helpMineLink(slug string) string     { return weblink.LendAHandSection(slug, "mine") }

// helpWouldRing reports whether a notification of type t about a patch would
// reach this person's bell at all: an account that is neither suspended nor
// deleted, and a level for the patch that does not drop it.
func helpWouldRing(db *database.DB, userID, nodeID string, t notifications.NotificationType) bool {
	var live bool
	if err := db.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM users WHERE id = ? AND deleted_at IS NULL AND suspended_at IS NULL)`, userID,
	).Scan(&live); err != nil || !live {
		return false
	}
	return !notifications.PatchLevelQuiets(db, userID, nodeID, t)
}

// helpRingOrAdmins is who hears of something a coordinator has to act on:
// of the people offered, the ones mayAct allows, and, where none of them
// would actually be rung (there are none, or each has quieted the patch
// below this type), the patch's active admins as well, so somebody who can
// act always is. The actor is left to the Notifier, which never rings
// them; actorKnows counts an actor who may act as told, since they did it.
func helpRingOrAdmins(db *database.DB, nodeID string, offered []string, mayAct func(string) bool,
	actorID string, actorKnows bool, t notifications.NotificationType) []string {
	out := []string{}
	seen := map[string]bool{}
	rung := false
	for _, uid := range offered {
		if seen[uid] || !mayAct(uid) {
			continue
		}
		seen[uid] = true
		out = append(out, uid)
		if uid == actorID {
			rung = rung || actorKnows
			continue
		}
		rung = rung || helpWouldRing(db, uid, nodeID, t)
	}
	if rung {
		return out
	}
	admins, err := idsList(db,
		`SELECT m.user_id FROM memberships m JOIN users u ON u.id = m.user_id
		  WHERE m.node_id = ? AND m.status = 'active' AND m.role = 'admin'
		    AND u.deleted_at IS NULL AND u.suspended_at IS NULL ORDER BY m.user_id`, nodeID)
	if err != nil {
		log.Printf("help ring admins of %s: %v", nodeID, err)
	}
	for _, uid := range admins {
		if !seen[uid] {
			seen[uid] = true
			out = append(out, uid)
		}
	}
	return out
}

// helpRequestCoordinators is who hears of something about one request that
// a coordinator has to act on: whoever covers its kind and area
// (helpAskRecipients) and may coordinate this request now, which leaves out
// the person it is for (a coordinator who asked for themselves cannot act on
// it) and anybody helpRequestView would not let coordinate it, or the
// patch's admins where none of those would be rung (helpRingOrAdmins).
func helpRequestCoordinators(db *database.DB, f helpRequestFacts, requestID, actorID string, actorKnows bool, t notifications.NotificationType) []string {
	mayAct := func(uid string) bool {
		if uid == f.RecipientID {
			return false
		}
		a, err := helpRequestView(db, uid, requestID)
		if err != nil {
			log.Printf("help request %s: view for %s: %v", requestID, uid, err)
			return false
		}
		return a.mayCoordinate()
	}
	covering, err := helpAskRecipients(db, f.NodeID, f.KindID, f.AreaID)
	if err != nil {
		log.Printf("help request %s: who covers it: %v", requestID, err)
	}
	return helpRingOrAdmins(db, f.NodeID, covering, mayAct, actorID, actorKnows, t)
}

// notifyHelpRequestReceived tells whoever may coordinate a new request
// (helpRequestCoordinators) that it is waiting. One entered by a coordinator
// is already open, and the others who cover it are told so. dates is how
// many dated requests were made together as one ask, told once.
func notifyHelpRequestReceived(db *database.DB, p helpPatch, requestID, actorID string, entered bool, dates int) {
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	recipients := helpRequestCoordinators(db, f, requestID, actorID, entered, notifications.HelpRequestReceived)
	if len(recipients) == 0 {
		return
	}
	what := "A request for " + f.where()
	if dates > 1 {
		what = fmt.Sprintf("A request for %s on %d dates", f.where(), dates)
	}
	title := "Somebody asked for a hand with " + f.where()
	body := what + " in " + p.Name + " is waiting for a coordinator to read it."
	if entered {
		title = "A request for " + f.where() + " was taken down"
		body = "A coordinator took down a request for " + f.where() + " in " + p.Name + ". It is open, and nobody is on it yet."
		if dates > 1 {
			body = fmt.Sprintf("A coordinator took down a request for %s on %d dates in %s. They are open, and nobody is on them yet.", f.where(), dates, p.Name)
		}
	}
	e := f.event(notifications.HelpRequestReceived, actorID, requestID, title, body, helpRequestsLink(p.Slug))
	e.Recipients = recipients
	notify(e)
}

// helpRequestsInArea adds, for an area about to be removed, the requests
// still waiting in it to moved (a request of each kind) and counts (how
// many of each kind), for notifyHelpRequestsMovedToNotSure.
func helpRequestsInArea(tx *sql.Tx, areaID string, moved map[string]string, counts map[string]int) error {
	rows, err := tx.Query(
		`SELECT kind_id, id FROM help_requests WHERE area_id = ? AND state IN ('received','open','given') ORDER BY created_at, id`, areaID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id string
		if err := rows.Scan(&kind, &id); err != nil {
			return err
		}
		if _, ok := moved[kind]; !ok {
			moved[kind] = id
		}
		counts[kind]++
	}
	return rows.Err()
}

// notifyHelpRequestsMovedToNotSure tells whoever covers "Not sure" for a
// kind that requests waiting in an area just deleted are now theirs: one
// notice per kind, however many requests moved. requests maps a kind to one
// of its moved requests (for the facts) and counts to how many moved.
func notifyHelpRequestsMovedToNotSure(db *database.DB, actorID string, requests map[string]string, counts map[string]int) {
	for kindID, requestID := range requests {
		f, ok := helpFactsOf(db, requestID)
		if !ok {
			continue
		}
		recipients := helpRequestCoordinators(db, f, requestID, actorID, false, notifications.HelpRequestReceived)
		if len(recipients) == 0 {
			continue
		}
		title := "Requests for " + f.KindName + " moved to " + helpNotSure
		body := fmt.Sprintf("An area of %s was removed, so %d requests for %s there are now under %s.", f.PatchName, counts[kindID], f.KindName, helpNotSure)
		if counts[kindID] == 1 {
			title = "A request for " + f.KindName + " moved to " + helpNotSure
			body = "An area of " + f.PatchName + " was removed, so a request for " + f.KindName + " there is now under " + helpNotSure + "."
		}
		e := f.event(notifications.HelpRequestReceived, actorID, requestID, title, body, helpRequestsLink(f.Slug))
		e.Recipients = recipients
		notify(e)
	}
}

// notifyHelpRequestAssigned tells each volunteer newly put on a request whom
// helpRingAssigned chose to tell. It promises only "the details", since the
// patch's own request has no person to see.
func notifyHelpRequestAssigned(db *database.DB, requestID, actorID string, userIDs []string) {
	if len(userIDs) == 0 {
		return
	}
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	for _, uid := range userIDs {
		e := f.event(notifications.HelpRequestAssigned, actorID, requestID,
			"Can you lend a hand with "+f.where()+"?",
			"A coordinator in "+f.PatchName+" asked you to help with a request for "+f.where()+". Accept it to see the details.",
			helpMineLink(f.Slug))
		e.TargetID = uid
		notify(e)
	}
}

// notifyHelpRequestsWithdrawn tells the volunteers who had accepted a
// request that it was withdrawn because the patch can no longer serve it,
// in one sentence with nothing about the person it was for.
func notifyHelpRequestsWithdrawn(db *database.DB, withdrawn []helpWithdrawal) {
	for _, w := range withdrawn {
		notifyHelpRequestUnassigned(db, w.RequestID, "", w.Accepted, "withdrawn")
	}
}

// notifyHelpRequestUnassigned tells volunteers they are no longer needed on
// a request, and why: taken off it, or the request was declined or
// withdrawn. Each body is one sentence.
func notifyHelpRequestUnassigned(db *database.DB, requestID, actorID string, userIDs []string, why string) {
	if len(userIDs) == 0 {
		return
	}
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	body := map[string]string{
		"taken_off":      "A coordinator took you off a request for " + f.where() + ", so you're not needed on it now.",
		"declined":       "A request for " + f.where() + " you were on was declined, so you're not needed on it now.",
		"withdrawn":      "A request for " + f.where() + " you were on was withdrawn, so you're not needed on it now.",
		"approval_ended": "You're no longer down to help with " + f.where() + ", so you're not needed on a request for it now.",
	}[why]
	for _, uid := range userIDs {
		e := f.event(notifications.HelpRequestUnassigned, actorID, requestID,
			"You're no longer needed for "+f.where(), body, helpMineLink(f.Slug))
		e.TargetID = uid
		notify(e)
	}
}

// notifyHelpRequestAnswered tells the person a request is for, where they
// have an account, what happened to it. A decline says the patch's message
// is on the page rather than quoting it.
func notifyHelpRequestAnswered(db *database.DB, requestID, actorID, what, helperName string) {
	f, ok := helpFactsOf(db, requestID)
	if !ok || f.RecipientID == "" {
		return
	}
	var title, body string
	switch what {
	case "opened":
		title = "Your request for " + f.KindName + " is open"
		body = "A coordinator in " + f.PatchName + " read your request and is finding somebody to help."
	case "declined":
		title = f.PatchName + " can't help with your request for " + f.KindName
		body = "A coordinator in " + f.PatchName + " declined your request for " + f.KindName + ". Any message they left is on the page."
	case "accepted":
		title = helperName + " will lend a hand with " + f.KindName
		body = helperName + " accepted your request for " + f.KindName + " in " + f.PatchName + "."
	case "given":
		title = "Did you get the help you asked for with " + f.KindName + "?"
		body = "A volunteer said your request for " + f.KindName + " in " + f.PatchName + " was done. Confirm it, or say it wasn't."
	default:
		return
	}
	e := f.event(notifications.HelpRequestAnswered, actorID, requestID, title, body, helpMineLink(f.Slug))
	e.TargetID = f.RecipientID
	notify(e)
}

// notifyHelpRequestHelperDeclined tells whoever may coordinate a request
// that a volunteer on it turned it down or can no longer help.
func notifyHelpRequestHelperDeclined(db *database.DB, requestID string, helper *model.User, hadAccepted bool) {
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	recipients := helpRequestCoordinators(db, f, requestID, helper.ID, false, notifications.HelpRequestHelperDeclined)
	if len(recipients) == 0 {
		return
	}
	name := personNameIn(db, helper, f.NodeID)
	title := name + " can't help with " + f.where()
	body := name + " turned down a request for " + f.where() + " in " + f.PatchName + "."
	if hadAccepted {
		body = name + " can no longer help with a request for " + f.where() + " in " + f.PatchName + "."
	}
	e := f.event(notifications.HelpRequestHelperDeclined, helper.ID, requestID, title, body, helpRequestsLink(f.Slug))
	e.Recipients = recipients
	notify(e)
}

// notifyHelpRequestGiven tells whoever covers a request for somebody with no
// account, or the patch's own request, that the help was marked given, so
// one of them can confirm it.
func notifyHelpRequestGiven(db *database.DB, requestID, actorID string) {
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	recipients := helpRequestCoordinators(db, f, requestID, actorID, false, notifications.HelpRequestGiven)
	if len(recipients) == 0 {
		return
	}
	body := "A volunteer said a request for " + f.where() + " in " + f.PatchName + " was done. Confirm it with the person it was for."
	if f.ForPatch {
		body = "A volunteer said a request for " + f.where() + " in " + f.PatchName + " was done. Confirm it, or say it wasn't."
	}
	e := f.event(notifications.HelpRequestGiven, actorID, requestID, "Help with "+f.where()+" was given", body,
		helpRequestsLink(f.Slug))
	e.Recipients = recipients
	notify(e)
}

// notifyHelpRequestNotDone tells whoever may coordinate a request, and the
// volunteers who had said they gave it, that it was not done and is open
// again: one sentence, each to the page they work from.
func notifyHelpRequestNotDone(db *database.DB, requestID, actorID string, helpers []string) {
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	title := "A request for " + f.where() + " is open again"
	body := "A request for " + f.where() + " in " + f.PatchName + " was marked done and wasn't, so it is open again."
	coordinators := helpRequestCoordinators(db, f, requestID, actorID, false, notifications.HelpRequestNotDone)
	told := map[string]bool{}
	if len(coordinators) > 0 {
		e := f.event(notifications.HelpRequestNotDone, actorID, requestID, title, body, helpRequestsLink(f.Slug))
		e.Recipients = coordinators
		notify(e)
		for _, uid := range coordinators {
			told[uid] = true
		}
	}
	rest := []string{}
	for _, uid := range helpers {
		if !told[uid] {
			rest = append(rest, uid)
		}
	}
	if len(rest) > 0 {
		e := f.event(notifications.HelpRequestNotDone, actorID, requestID, title, body, helpMineLink(f.Slug))
		e.Recipients = rest
		notify(e)
	}
}
