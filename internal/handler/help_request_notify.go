package handler

import (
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
	RecipientID             string
}

func helpFactsOf(db *database.DB, requestID string) (helpRequestFacts, bool) {
	var f helpRequestFacts
	var areaID, areaName, recipient *string
	if err := db.QueryRow(
		`SELECT r.node_id, n.slug, n.name, r.kind_id, k.name, r.area_id, a.name, hr.user_id
		   FROM help_requests r JOIN nodes n ON n.id = r.node_id JOIN help_kinds k ON k.id = r.kind_id
		   JOIN help_recipients hr ON hr.id = r.recipient_id
		   LEFT JOIN help_areas a ON a.id = r.area_id
		  WHERE r.id = ?`, requestID,
	).Scan(&f.NodeID, &f.Slug, &f.PatchName, &f.KindID, &f.KindName, &areaID, &areaName, &recipient); err != nil {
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

// notifyHelpRequestReceived tells whoever covers a new request's kind and
// area, or the patch's admins where nobody does (helpAskRecipients), that it
// is waiting. One entered by a coordinator is already open, and the others
// who cover it are told so.
func notifyHelpRequestReceived(db *database.DB, p helpPatch, requestID, kindID, kindName string, areaID *string, actorID string, entered bool) {
	f := helpRequestFacts{NodeID: p.ID, Slug: p.Slug, PatchName: p.Name, KindID: kindID, KindName: kindName, AreaID: areaID}
	if areaID != nil {
		if err := db.QueryRow(`SELECT name FROM help_areas WHERE id = ?`, *areaID).Scan(&f.AreaName); err != nil {
			log.Printf("help request %s: area: %v", requestID, err)
		}
	}
	recipients := helpAskRecipients(db, p.ID, kindID, areaID)
	if len(recipients) == 0 {
		return
	}
	title := "Somebody asked for a hand with " + f.where()
	body := "A request for " + f.where() + " in " + p.Name + " is waiting for a coordinator to read it."
	if entered {
		title = "A request for " + f.where() + " was taken down"
		body = "A coordinator took down a request for " + f.where() + " in " + p.Name + ". It is open, and nobody is on it yet."
	}
	e := f.event(notifications.HelpRequestReceived, actorID, requestID, title, body, helpRequestsLink(p.Slug))
	e.Recipients = recipients
	notify(e)
}

// notifyHelpRequestAssigned tells each volunteer newly put on a request.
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
			"A coordinator in "+f.PatchName+" asked you to help with a request for "+f.where()+". Accept it to see where and who it is for.",
			helpMineLink(f.Slug))
		e.TargetID = uid
		notify(e)
	}
}

// notifyHelpRequestUnassigned tells volunteers they are no longer needed on
// a request, and why: taken off it, or the request was declined or
// withdrawn.
func notifyHelpRequestUnassigned(db *database.DB, requestID, actorID string, userIDs []string, why string) {
	if len(userIDs) == 0 {
		return
	}
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	body := map[string]string{
		"taken_off": "A coordinator took you off a request for " + f.where() + ". You're not needed on it now.",
		"declined":  "A request for " + f.where() + " you were on was declined. You're not needed on it now.",
		"withdrawn": "A request for " + f.where() + " you were on was withdrawn. You're not needed on it now.",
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
		title = "Did your help with " + f.KindName + " arrive?"
		body = "A volunteer said your request for " + f.KindName + " in " + f.PatchName + " was done. Confirm it when it has."
	default:
		return
	}
	e := f.event(notifications.HelpRequestAnswered, actorID, requestID, title, body, helpMineLink(f.Slug))
	e.TargetID = f.RecipientID
	notify(e)
}

// notifyHelpRequestHelperDeclined tells whoever covers a request that a
// volunteer on it turned it down or can no longer come.
func notifyHelpRequestHelperDeclined(db *database.DB, requestID string, helper *model.User, a helpRequestAccess) {
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	recipients := helpAskRecipients(db, f.NodeID, f.KindID, f.AreaID)
	if len(recipients) == 0 {
		return
	}
	name := personNameIn(db, helper, f.NodeID)
	title := name + " can't help with " + f.where()
	body := name + " turned down a request for " + f.where() + " in " + f.PatchName + "."
	if a.Accepted {
		body = name + " can no longer come for a request for " + f.where() + " in " + f.PatchName + "."
	}
	e := f.event(notifications.HelpRequestHelperDeclined, helper.ID, requestID, title, body, helpRequestsLink(f.Slug))
	e.Recipients = recipients
	notify(e)
}

// notifyHelpRequestGiven tells whoever covers a request for somebody with no
// account that the help was marked given, so one of them can confirm it for
// that person.
func notifyHelpRequestGiven(db *database.DB, requestID, actorID string) {
	f, ok := helpFactsOf(db, requestID)
	if !ok {
		return
	}
	recipients := helpAskRecipients(db, f.NodeID, f.KindID, f.AreaID)
	if len(recipients) == 0 {
		return
	}
	e := f.event(notifications.HelpRequestGiven, actorID, requestID,
		"Help with "+f.where()+" was given",
		"A volunteer said a request for "+f.where()+" in "+f.PatchName+" was done. Confirm it with the person it was for.",
		helpRequestsLink(f.Slug))
	e.Recipients = recipients
	notify(e)
}
