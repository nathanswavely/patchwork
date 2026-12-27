package handler

import (
	"database/sql"
	"encoding/json"

	"github.com/patchwork-toolkit/patchwork/internal/notifications"
)

// A help request as each person who may read it reads it
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 1 and 9). How much of a request a person may read is
// helpRequestViewSQL's, in help_room.go; this file shapes what that view
// allows and nothing more. A field a view may not have is left out of the
// JSON, never sent empty, so a page cannot show what it was not given and a
// test can tell an omitted address from an empty one.

// helpRecipientOut is the person a request is for, as a volunteer who
// accepted and a coordinator read them. A member is named as the patch knows
// them, with the way to reach them they gave when asking, if any; a person
// with no account is the name and contact a coordinator took down.
type helpRecipientOut struct {
	Name    string `json:"name"`
	Contact string `json:"contact"`
	// ContactCall and ContactText are what the person ticked beside a phone
	// number: a call, a text or both. Both false means they did not say.
	ContactCall bool    `json:"contact_call"`
	ContactText bool    `json:"contact_text"`
	IsMember    bool    `json:"is_member"`
	UserID      *string `json:"user_id"`
	Username    *string `json:"username"`
}

// helpRecipientSlot is the recipient field of a request as one view reads
// it: absent from a view that may not have it, an object where the request
// is for a person, and null where it is the patch's own and is for nobody.
type helpRecipientSlot struct {
	sent bool
	who  *helpRecipientOut
}

func (s helpRecipientSlot) IsZero() bool { return !s.sent }

func (s helpRecipientSlot) MarshalJSON() ([]byte, error) { return json.Marshal(s.who) }

// helpHelperOut is one volunteer on a request.
type helpHelperOut struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Accepted    bool   `json:"accepted"`
	Given       bool   `json:"given"`
	// Quieted, on a coordinator's read only: this person set the patch to
	// "nothing", so being put on a request or taken off it does not ring
	// them (PatchLevelQuiets). The coordinator reaches them another way.
	Quieted bool `json:"quieted,omitempty"`
	// Contact is how the volunteer said to reach them for this kind of help
	// (help_volunteers.contact), with what they ticked beside a phone number.
	// Sent to a coordinator, and to the person the request is for about a
	// volunteer who accepted, until the request closes (helpShape). Absent
	// from every other read, and "" where the volunteer gave none.
	Contact     *string `json:"contact,omitempty"`
	ContactCall *bool   `json:"contact_call,omitempty"`
	ContactText *bool   `json:"contact_text,omitempty"`

	contact      string
	call, texted bool
}

// helpWithContact returns the volunteers with the way each said to reach
// them. helpHelpersOf and helpCandidatesOf read it for every row and send it
// to nobody; the view that may have it asks here.
func helpWithContact(people []helpHelperOut) []helpHelperOut {
	out := make([]helpHelperOut, len(people))
	for i, p := range people {
		c, call, text := p.contact, p.call, p.texted
		p.Contact, p.ContactCall, p.ContactText = &c, &call, &text
		out[i] = p
	}
	return out
}

// helpMyHelp is the viewer's own place on a request they were put on.
type helpMyHelp struct {
	Accepted bool `json:"accepted"`
	Given    bool `json:"given"`
}

// helpRequestOut is a request as one viewer reads it. The fields without
// omitempty are sent to every view; the rest only to the views named.
type helpRequestOut struct {
	ID          string  `json:"id"`
	View        string  `json:"view"`
	KindID      string  `json:"kind_id"`
	KindName    string  `json:"kind_name"`
	AreaID      *string `json:"area_id"`
	AreaName    *string `json:"area_name"`
	State       string  `json:"state"`
	Description string  `json:"description"`
	WantedAt    *string `json:"wanted_at"`
	WantedUntil *string `json:"wanted_until"`
	HandsWanted int     `json:"hands_wanted"`
	GroupID     *string `json:"group_id"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
	ClosedAt    *string `json:"closed_at"`
	// Erased is a request whose personal details were emptied (decision 17).
	Erased bool `json:"erased"`
	// ForPatch is a request for nobody in particular, the patch's own. Its
	// recipient, where a view reads one, is null.
	ForPatch bool `json:"for_patch"`
	// Unfilled: fewer volunteers have accepted than hands are wanted.
	Unfilled bool `json:"unfilled"`
	// Can says which acts this viewer may take on the request as it stands.
	Can map[string]bool `json:"can"`

	// own, helping and coordinating. Never helped: a volunteer who said the
	// help was given, or whose request closed, no longer holds it.
	Address *string `json:"address,omitempty"`
	// own and coordinating: the patch's message on a declined request.
	DeclinedMessage *string `json:"declined_message,omitempty"`
	// own, helping (who accepted) and coordinating (everybody on it).
	Helpers *[]helpHelperOut `json:"helpers,omitempty"`
	// helping and coordinating: the person it is for, or null for the
	// patch's own request.
	Recipient helpRecipientSlot `json:"recipient,omitzero"`
	// coordinating.
	EnteredByName   *string `json:"entered_by_name,omitempty"`
	ReviewedByName  *string `json:"reviewed_by_name,omitempty"`
	ReviewedAt      *string `json:"reviewed_at,omitempty"`
	ConfirmedByName *string `json:"confirmed_by_name,omitempty"`
	// coordinating, on GET /api/v1/help/requests/{id} of an open request:
	// who may be put on it now (helpMayHelpSQL).
	Candidates *[]helpHelperOut `json:"candidates,omitempty"`
	// offered, helped and helping.
	MyHelp *helpMyHelp `json:"my_help,omitempty"`
}

// helpRequestRow is everything one query reads about a request, before the
// view decides what of it is sent.
type helpRequestRow struct {
	out                                helpRequestOut
	nodeID                             string
	address, declined, reviewedAt      string
	recipName, recipContact            string
	recipCall, recipText               bool
	recipUserID, recipUsername         sql.NullString
	recipShown                         string
	recipMember                        bool
	enteredBy, reviewedBy, confirmedBy sql.NullString
	assigned, accepted, given          bool
	recipient                          bool
}

// helpRequestSelect is the SELECT every read of requests shares: the view
// first, then the row. It reads from helpRequestFromSQL, so the viewer's id
// is the first parameter bound.
func helpRequestSelect() string {
	return `SELECT ` + helpRequestViewSQL() + `, r.id, r.node_id, r.kind_id, k.name, r.area_id, a.name, r.state,
		r.description, r.address, r.wanted_at, r.wanted_until, r.hands_wanted, r.group_id,
		r.created_at, r.updated_at, r.closed_at, r.erased_at IS NOT NULL, r.recipient_id IS NULL,
		r.declined_message, COALESCE(r.reviewed_at, ''),
		COALESCE(hr.name, ''), COALESCE(hr.contact, ''), COALESCE(hr.contact_call, 0), COALESCE(hr.contact_text, 0), hr.user_id, CASE WHEN ru.id IS NULL THEN NULL ELSE ` + usernameExpr("ru") + ` END,
		CASE WHEN ru.id IS NULL THEN '' ELSE ` + patchNameExpr("ru", "r.node_id") + ` END,
		EXISTS (SELECT 1 FROM memberships rm WHERE rm.user_id = hr.user_id AND rm.node_id = r.node_id
		         AND rm.status = 'active' AND rm.role IN ('member','admin')),
		CASE WHEN eu.id IS NULL THEN NULL ELSE ` + patchNameExpr("eu", "r.node_id") + ` END,
		CASE WHEN vu.id IS NULL THEN NULL ELSE ` + patchNameExpr("vu", "r.node_id") + ` END,
		CASE WHEN cu.id IS NULL THEN NULL ELSE ` + patchNameExpr("cu", "r.node_id") + ` END,
		hh.user_id IS NOT NULL, hh.accepted_at IS NOT NULL, hh.given_at IS NOT NULL,
		COALESCE(hr.user_id = hme.id, 0)` + helpRequestFromSQL + `
	   JOIN help_kinds k ON k.id = r.kind_id
	   LEFT JOIN help_areas a ON a.id = r.area_id
	   LEFT JOIN users ru ON ru.id = hr.user_id
	   LEFT JOIN users eu ON eu.id = r.entered_by
	   LEFT JOIN users vu ON vu.id = r.reviewed_by
	   LEFT JOIN users cu ON cu.id = r.confirmed_by
	   LEFT JOIN help_request_helpers hh ON hh.request_id = r.id AND hh.user_id = hme.id`
}

// scanHelpRequests runs a query built on helpRequestSelect and returns its
// rows, views 'none' left out.
func scanHelpRequests(q sqlExecutor, query string, args ...any) ([]helpRequestRow, error) {
	out := []helpRequestRow{}
	rows, err := q.Query(query, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r helpRequestRow
		var areaID, areaName, wantedAt, wantedUntil, groupID, closedAt sql.NullString
		if err := rows.Scan(&r.out.View, &r.out.ID, &r.nodeID, &r.out.KindID, &r.out.KindName, &areaID, &areaName,
			&r.out.State, &r.out.Description, &r.address, &wantedAt, &wantedUntil, &r.out.HandsWanted, &groupID,
			&r.out.CreatedAt, &r.out.UpdatedAt, &closedAt, &r.out.Erased, &r.out.ForPatch, &r.declined, &r.reviewedAt,
			&r.recipName, &r.recipContact, &r.recipCall, &r.recipText, &r.recipUserID, &r.recipUsername, &r.recipShown, &r.recipMember,
			&r.enteredBy, &r.reviewedBy, &r.confirmedBy,
			&r.assigned, &r.accepted, &r.given, &r.recipient); err != nil {
			return out, err
		}
		if r.out.View == helpViewNone {
			continue
		}
		if areaID.Valid {
			r.out.AreaID, r.out.AreaName = &areaID.String, &areaName.String
		}
		r.out.WantedAt = nullStringPtr(wantedAt)
		r.out.WantedUntil = nullStringPtr(wantedUntil)
		r.out.GroupID = nullStringPtr(groupID)
		r.out.ClosedAt = nullStringPtr(closedAt)
		out = append(out, r)
	}
	return out, rows.Err()
}

func nullStringPtr(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	v := s.String
	return &v
}

// helpHelpersOf returns the volunteers on a request, in the order they were
// put on it. Only people the patch may still be shown: an active member or
// admin with an account neither suspended nor deleted. A row held through an
// interim ban is kept by the trigger and shown to nobody until the vote
// settles. acceptedOnly narrows it to those who accepted.
func helpHelpersOf(q sqlExecutor, requestID, nodeID string, acceptedOnly bool) ([]helpHelperOut, error) {
	out := []helpHelperOut{}
	query := `SELECT h.user_id, ` + usernameExpr("u") + `, ` + patchNameExpr("u", "?") + `,
		h.accepted_at IS NOT NULL, h.given_at IS NOT NULL,
		COALESCE(hv.contact, ''), COALESCE(hv.contact_call, 0), COALESCE(hv.contact_text, 0)
		   FROM help_request_helpers h JOIN users u ON u.id = h.user_id
		   JOIN help_requests hq ON hq.id = h.request_id
		   LEFT JOIN help_volunteers hv ON hv.kind_id = hq.kind_id AND hv.user_id = h.user_id
		  WHERE h.request_id = ? AND ` + helpActiveIn("h.user_id", "?")
	if acceptedOnly {
		query += ` AND h.accepted_at IS NOT NULL`
	}
	rows, err := q.Query(query+` ORDER BY h.assigned_at, h.user_id`, nodeID, requestID, nodeID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var h helpHelperOut
		if err := rows.Scan(&h.UserID, &h.Username, &h.DisplayName, &h.Accepted, &h.Given, &h.contact, &h.call, &h.texted); err != nil {
			return out, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// helpCandidatesOf returns who may be put on an open request now, by
// helpMayHelpSQL, leaving out the person it is for and anybody they and the
// volunteer have blocked between them (helpBlockedApartSQL), neither of which
// leaves anybody out of the patch's own request, named as the
// patch knows them. Accepted and Given are false: nobody here is on it yet,
// or they are listed under helpers. It is helpMayHelpOn asked of every
// volunteer of the kind, so the list and the PUT cannot disagree.
func helpCandidatesOf(q sqlExecutor, requestID string) ([]helpHelperOut, error) {
	out := []helpHelperOut{}
	rows, err := q.Query(
		`SELECT u.id, `+usernameExpr("u")+`, `+patchNameExpr("u", "r.node_id")+`,
		        hv.contact, hv.contact_call, hv.contact_text
		   FROM help_requests r LEFT JOIN help_recipients hr ON hr.id = r.recipient_id
		   JOIN help_volunteers hv ON hv.kind_id = r.kind_id
		   JOIN users u ON u.id = hv.user_id
		  WHERE r.id = ? AND COALESCE(hr.user_id <> u.id, 1)
		    AND NOT EXISTS (SELECT 1 FROM help_request_helpers h WHERE h.request_id = r.id AND h.user_id = u.id)
		    AND `+helpMayHelpSQL("u.id", "r.kind_id", "r.area_id", "r.node_id")+`
		    AND NOT `+helpBlockedApartSQL("hr.user_id", "u.id")+`
		  ORDER BY 3, u.id`, requestID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var h helpHelperOut
		if err := rows.Scan(&h.UserID, &h.Username, &h.DisplayName, &h.contact, &h.call, &h.texted); err != nil {
			return out, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// helpShape decides what of a row its view sends, and fills the helpers.
// asView narrows a row to a lesser view than the gate allows, where a
// surface promises one (the caller's own requests are read as their own);
// "" keeps the gate's.
func helpShape(q sqlExecutor, r helpRequestRow, asView string, candidates bool) (helpRequestOut, error) {
	o := r.out
	if asView != "" {
		o.View = asView
	}
	str := func(s string) *string { return &s }

	accepted, err := helpHelpersOf(q, o.ID, r.nodeID, true)
	if err != nil {
		return o, err
	}
	o.Unfilled = len(accepted) < o.HandsWanted

	switch o.View {
	case helpViewOwn:
		o.Address = str(r.address)
		o.DeclinedMessage = str(r.declined)
		o.Helpers = &accepted
		// The person it is for reads how to reach a volunteer who accepted
		// while the help is still to come or to be confirmed, the mirror of
		// the address a volunteer holds only while they need it.
		if o.State == "open" || o.State == "given" {
			with := helpWithContact(accepted)
			o.Helpers = &with
		}
	case helpViewOffered, helpViewHelped:
		o.MyHelp = &helpMyHelp{Accepted: r.accepted, Given: r.given}
	case helpViewHelping, helpViewCoordinating:
		o.Address = str(r.address)
		o.Recipient.sent = true
		if !o.ForPatch {
			rec := &helpRecipientOut{Name: r.recipName, Contact: r.recipContact, ContactCall: r.recipCall, ContactText: r.recipText, IsMember: r.recipMember}
			if r.recipUserID.Valid {
				rec.Name = r.recipShown
				rec.UserID = &r.recipUserID.String
				rec.Username = nullStringPtr(r.recipUsername)
			}
			o.Recipient.who = rec
		}
		if o.View == helpViewHelping {
			o.Helpers = &accepted
			o.MyHelp = &helpMyHelp{Accepted: r.accepted, Given: r.given}
			break
		}
		all, err := helpHelpersOf(q, o.ID, r.nodeID, false)
		if err != nil {
			return o, err
		}
		helpMarkQuieted(q, r.nodeID, all)
		all = helpWithContact(all)
		o.Helpers = &all
		o.DeclinedMessage = str(r.declined)
		o.EnteredByName = nullStringPtr(r.enteredBy)
		o.ReviewedByName = nullStringPtr(r.reviewedBy)
		o.ConfirmedByName = nullStringPtr(r.confirmedBy)
		if r.reviewedAt != "" {
			o.ReviewedAt = str(r.reviewedAt)
		}
		if r.assigned {
			o.MyHelp = &helpMyHelp{Accepted: r.accepted, Given: r.given}
		}
		if candidates && o.State == "open" && !o.Erased {
			c, err := helpCandidatesOf(q, o.ID)
			if err != nil {
				return o, err
			}
			helpMarkQuieted(q, r.nodeID, c)
			c = helpWithContact(c)
			o.Candidates = &c
		}
	}
	o.Can = helpCan(o.View, o.State, r)
	return o, nil
}

// helpMarkQuieted marks, on a coordinator's read, the people whom being put
// on a request or taken off it would not ring, because they set the patch to
// "nothing" (notifications.PatchLevelQuiets).
func helpMarkQuieted(q sqlExecutor, nodeID string, people []helpHelperOut) {
	for i := range people {
		people[i].Quieted = notifications.PatchLevelQuiets(q, people[i].UserID, nodeID, notifications.HelpRequestAssigned)
	}
}

// helpCan is which acts the viewer may take now, by the gate's rules and
// the request's state, so a page offers only the buttons that will work.
func helpCan(view, state string, r helpRequestRow) map[string]bool {
	a := helpRequestAccess{Level: view, State: state, Recipient: r.recipient,
		RecipientHasAccount: r.recipUserID.Valid, Assigned: r.assigned, Accepted: r.accepted, Given: r.given}
	open := state == "open"
	return map[string]bool{
		"review":        a.mayCoordinate() && state == "received",
		"decline":       a.mayCoordinate() && (state == "received" || state == "open"),
		"assign":        a.mayCoordinate() && open,
		"accept":        a.mayAnswerOffer() && !a.Accepted && open,
		"decline_offer": a.mayAnswerOffer() && open,
		"mark_given":    a.mayMarkGiven() && (open || state == "given"),
		"confirm":       a.mayConfirm() && state == "given",
		"not_done":      a.mayConfirm() && state == "given",
		"withdraw":      a.mayWithdraw() && (state == "received" || open),
	}
}
