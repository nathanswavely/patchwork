package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// Asking a patch for a hand, and reading the requests
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decisions 1, 6 and 9). A member asks for themselves, or a coordinator or
// an admin takes one down for somebody who phoned or walked in, who needs no
// account. Who may ask is helpMayAskFor, and how much of a request each
// person reads is helpRequestViewSQL, both in help_room.go; this file asks
// them and decides nothing itself. What a request goes on to do is in
// help_request_acts.go, and where it stands is help_request_state.go's.

const (
	maxHelpRequestDescription = 2000
	maxHelpRequestAddress     = 300
	maxHelpRecipientName      = 100
	maxHelpRecipientContact   = 200
	maxHelpDeclineMessage     = 1000
	maxHelpHandsWanted        = 20
	// How many dated requests one ask may make together (dates).
	maxHelpRequestDates = 31
	// How many of a person's own requests, and of the ones they help on,
	// GET .../help/requests/mine returns, newest first.
	maxHelpMine = 100
)

// helpGroupID is the shape a group_id takes: the client's own token for
// requests made together, such as a meal train's dated asks.
var helpGroupID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// helpWhen reads a wanted_at or wanted_until: a date (2026-12-20) or an
// instant (RFC 3339, stored in UTC). Empty is none.
func helpWhen(raw *string, field string) (*string, time.Time, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, time.Time{}, nil
	}
	s := strings.TrimSpace(*raw)
	if d, err := time.Parse("2006-01-02", s); err == nil {
		return &s, d, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		out := t.UTC().Format(time.RFC3339)
		return &out, t, nil
	}
	return nil, time.Time{}, helpBad("%s is a date like 2026-12-20 or a time like 2026-12-20T09:00:00Z", field)
}

type helpRequestBody struct {
	KindID      string  `json:"kind_id"`
	AreaID      *string `json:"area_id"`
	Description string  `json:"description"`
	Address     string  `json:"address"`
	WantedAt    *string `json:"wanted_at"`
	WantedUntil *string `json:"wanted_until"`
	HandsWanted *int    `json:"hands_wanted"`
	GroupID     *string `json:"group_id"`
	// Dates is several dated asks made as one: a request per date, sharing
	// a group_id the server makes. Each is a wanted_at.
	Dates []string `json:"dates"`
	// Contact is how a member asking for themselves may be reached, if they
	// want to say. Absent keeps what they said last time; "" clears it.
	Contact *string `json:"contact"`
	// ContactCall and ContactText are what the member ticked beside a phone
	// number. They are stored with a contact that is sent, and cleared with
	// one that is cleared.
	ContactCall bool `json:"contact_call"`
	ContactText bool `json:"contact_text"`
	For         *struct {
		Name        string `json:"name"`
		Contact     string `json:"contact"`
		ContactCall bool   `json:"contact_call"`
		ContactText bool   `json:"contact_text"`
	} `json:"for"`
	// ForPatch is a request for nobody in particular, the patch's own: hands
	// to staff an event, a clean-up of a shared lot. It is entered as one
	// for somebody else is, by the same people, and goes without "for".
	ForPatch bool `json:"for_patch"`
}

// helpRequestDates checks the dates of an ask made for several, and returns
// each as a wanted_at. A list of dates goes alone: not with a wanted_at, a
// wanted_until or a group_id of the client's, since the dates are the times
// and the group is the server's.
func helpRequestDates(req helpRequestBody) ([]*string, error) {
	if req.Dates == nil {
		return []*string{req.WantedAt}, nil
	}
	if len(req.Dates) == 0 || len(req.Dates) > maxHelpRequestDates {
		return nil, helpBad("dates is from 1 to %d dates or times", maxHelpRequestDates)
	}
	if (req.WantedAt != nil && *req.WantedAt != "") || (req.WantedUntil != nil && *req.WantedUntil != "") ||
		(req.GroupID != nil && *req.GroupID != "") {
		return nil, helpBad("dates goes alone, without wanted_at, wanted_until or group_id")
	}
	seen := map[string]bool{}
	out := make([]*string, 0, len(req.Dates))
	for _, d := range req.Dates {
		d := d
		when, _, err := helpWhen(&d, "each of dates")
		if err != nil {
			return nil, err
		}
		if when == nil {
			return nil, helpBad("each of dates is a date like 2026-12-20 or a time like 2026-12-20T09:00:00Z")
		}
		if seen[*when] {
			return nil, helpBad("dates names %s twice", *when)
		}
		seen[*when] = true
		out = append(out, when)
	}
	return out, nil
}

// helpRequestFields checks and cleans what a request says, into the row to
// insert. The kind is the caller's to have checked.
func helpRequestFields(tx *sql.Tx, nodeID string, req helpRequestBody) (helpNewRequest, error) {
	n := helpNewRequest{NodeID: nodeID, KindID: req.KindID, HandsWanted: 1}
	areas, err := helpAreasOf(tx, nodeID)
	if err != nil {
		return n, err
	}
	if req.AreaID != nil && strings.TrimSpace(*req.AreaID) != "" {
		id := strings.TrimSpace(*req.AreaID)
		found := false
		for _, a := range areas {
			found = found || a.ID == id
		}
		if !found {
			return n, helpBad("that area is not one of this patch's")
		}
		n.AreaID = &id
	}
	if n.Description, err = cleanHelpText(req.Description, "The description", maxHelpRequestDescription); err != nil {
		return n, err
	}
	if n.Address, err = cleanHelpText(req.Address, "The address", maxHelpRequestAddress); err != nil {
		return n, err
	}
	var at, until time.Time
	if n.WantedAt, at, err = helpWhen(req.WantedAt, "wanted_at"); err != nil {
		return n, err
	}
	if n.WantedUntil, until, err = helpWhen(req.WantedUntil, "wanted_until"); err != nil {
		return n, err
	}
	if n.WantedUntil != nil && n.WantedAt == nil {
		return n, helpBad("wanted_until needs a wanted_at")
	}
	if n.WantedUntil != nil && until.Before(at) {
		return n, helpBad("wanted_until cannot be before wanted_at")
	}
	if req.HandsWanted != nil {
		if *req.HandsWanted < 1 || *req.HandsWanted > maxHelpHandsWanted {
			return n, helpBad("hands_wanted is from 1 to %d", maxHelpHandsWanted)
		}
		n.HandsWanted = *req.HandsWanted
	}
	if req.GroupID != nil && *req.GroupID != "" {
		if !helpGroupID.MatchString(*req.GroupID) {
			return n, helpBad("group_id is up to 64 letters, digits, dashes and underscores")
		}
		g := *req.GroupID
		n.GroupID = &g
	}
	return n, nil
}

// helpMemberRecipient returns the id of the recipient row for a member of
// the patch, making it if there is none. One row per member per patch. A
// contact, where given, is how they said to reach them, kept on that row and
// erased with it (helpErase).
func helpMemberRecipient(tx *sql.Tx, nodeID, userID string, contact *string, call, text bool) (string, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.Exec(
		`INSERT INTO help_recipients (id, node_id, user_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (node_id, user_id) WHERE user_id IS NOT NULL
		 DO UPDATE SET erased_at = NULL, updated_at = excluded.updated_at`,
		auth.NewUUIDv7(), nodeID, userID, now, now); err != nil {
		return "", err
	}
	var id string
	if err := tx.QueryRow(`SELECT id FROM help_recipients WHERE node_id = ? AND user_id = ?`, nodeID, userID).Scan(&id); err != nil {
		return "", err
	}
	if contact != nil {
		if *contact == "" {
			call, text = false, false
		}
		if _, err := tx.Exec(`UPDATE help_recipients SET contact = ?, contact_call = ?, contact_text = ?, updated_at = ? WHERE id = ?`,
			*contact, call, text, now, id); err != nil {
			return "", err
		}
	}
	return id, nil
}

// helpRequestOf reads one request as the viewer may see it, or reports it
// not found. candidates adds who may be put on an open request, for a
// coordinator's read of it.
func helpRequestOf(q sqlExecutor, viewerID, requestID string, candidates bool) (helpRequestOut, bool, error) {
	rows, err := scanHelpRequests(q, helpRequestSelect()+` WHERE r.id = ?`, viewerID, requestID)
	if err != nil || len(rows) != 1 {
		return helpRequestOut{}, false, err
	}
	out, err := helpShape(q, rows[0], "", candidates)
	return out, err == nil, err
}

// CreateHelpRequest handles POST /api/v1/nodes/{slug}/help/requests.
//
// With dates (up to 31 dates or times), one ask makes a request per date,
// all sharing a group_id the server makes, in one transaction: one recipient
// row, one notice to the coordinators, one use of the asker's allowance. The
// answer is then 201 {"group_id": ..., "requests": [...]}, each request as
// the caller reads it. Without dates it is one request, answered as itself.
//
// A member asking for themselves may say how to reach them (contact, at most
// 200 characters), kept for the coordinators and the volunteer who accepts.
// Without "for", the caller asks for themselves: the kind must take requests
// from members (a 404 where it takes none) and the caller must be an active
// member or admin (a 403). The request is born received. With "for", the
// caller takes one down for somebody else: they must be in the patch's help
// room (a 404) and cover the kind and the area (a 403), the kind must be
// switched on (a 409), and a name and one way to reach the person are
// required. That request is born open, read by whoever entered it. With
// "for_patch": true instead, the request is the patch's own and for nobody:
// the same people may enter it on the same terms, it names no person, and
// sending "for" with it is a 400.
func CreateHelpRequest(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		p, ok := helpPatchOf(db, r.PathValue("slug"))
		if !ok || p.Status != "active" {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		var req helpRequestBody
		decodeErr := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req)
		entered := decodeErr == nil && (req.For != nil || req.ForPatch)

		var kindName string
		var kindActive bool
		kindErr := db.QueryRow(
			`SELECT k.name, k.active FROM help_kinds k WHERE k.id = ? AND k.node_id = ?`, req.KindID, p.ID,
		).Scan(&kindName, &kindActive)
		if kindErr != nil && !errors.Is(kindErr, sql.ErrNoRows) {
			log.Printf("help request in %s: kind: %v", p.ID, kindErr)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		if entered {
			if _, _, ok := helpRoom(db, w, user, p.Slug); !ok {
				return
			}
			if kindErr != nil {
				http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
				return
			}
			var area *string
			if req.AreaID != nil && *req.AreaID != "" {
				area = req.AreaID
			}
			covers, err := helpCoversArea(db, user.ID, req.KindID, area)
			if err != nil {
				log.Printf("help request in %s: cover: %v", p.ID, err)
				http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
				return
			}
			if !covers {
				writeJSONError(w, http.StatusForbidden, "You don't coordinate this kind of help in that area.")
				return
			}
			if !kindActive {
				writeJSONError(w, http.StatusConflict, "This kind of help is switched off.")
				return
			}
		} else {
			var takes bool
			if kindErr == nil {
				if err := db.QueryRow(
					`SELECT `+helpKindTakesRequestsSQL("k")+` FROM help_kinds k WHERE k.id = ?`, req.KindID,
				).Scan(&takes); err != nil {
					log.Printf("help request in %s: takes: %v", p.ID, err)
				}
			}
			if !takes {
				http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
				return
			}
			may, err := helpMayAskFor(db, user.ID, req.KindID)
			if err != nil {
				log.Printf("help request in %s: may ask: %v", p.ID, err)
				http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
				return
			}
			if !may {
				writeJSONError(w, http.StatusForbidden, "Only members of this patch can ask it for a hand.")
				return
			}
		}

		var ids []string
		var areaID, groupID *string
		if !helpWrite(db, w, "create help request in "+p.ID, func(tx *sql.Tx) error {
			if decodeErr != nil {
				return helpBad("invalid request body")
			}
			if req.For != nil && req.ForPatch {
				return helpBad("A request is for a person or for the patch, not both.")
			}
			dates, err := helpRequestDates(req)
			if err != nil {
				return err
			}
			if req.Dates != nil {
				req.WantedAt = dates[0]
			}
			n, err := helpRequestFields(tx, p.ID, req)
			if err != nil {
				return err
			}
			areaID = n.AreaID
			if req.Dates != nil {
				g := auth.NewUUIDv7()
				n.GroupID, groupID = &g, &g
			}
			if entered {
				// The area is checked against the patch above, and covering
				// it is checked again here, in case it named one this person
				// does not coordinate once cleaned.
				if covers, err := helpCoversArea(tx, user.ID, n.KindID, n.AreaID); err != nil {
					return err
				} else if !covers {
					return errHelpRefused{http.StatusForbidden, "You don't coordinate this kind of help in that area."}
				}
				by := user.ID
				n.EnteredBy, n.Entered = &by, true
			}
			if req.For != nil {
				name, err := cleanHelpLine(req.For.Name, "The name of the person it is for", 1, maxHelpRecipientName)
				if err != nil {
					return err
				}
				contact, err := cleanHelpLine(req.For.Contact, "A way to reach them", 1, maxHelpRecipientContact)
				if err != nil {
					return err
				}
				n.RecipientID = auth.NewUUIDv7()
				now := time.Now().UTC().Format(time.RFC3339)
				if _, err := tx.Exec(
					`INSERT INTO help_recipients (id, node_id, name, contact, contact_call, contact_text, entered_by, created_at, updated_at)
					 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					n.RecipientID, p.ID, name, contact, req.For.ContactCall, req.For.ContactText, user.ID, now, now); err != nil {
					return err
				}
			} else if !req.ForPatch {
				var contact *string
				if req.Contact != nil {
					c, err := cleanHelpLine(*req.Contact, "A way to reach you", 0, maxHelpRecipientContact)
					if err != nil {
						return err
					}
					contact = &c
				}
				if n.RecipientID, err = helpMemberRecipient(tx, p.ID, user.ID, contact, req.ContactCall, req.ContactText); err != nil {
					return err
				}
			}
			for _, when := range dates {
				one := n
				one.ID = auth.NewUUIDv7()
				if req.Dates != nil {
					one.WantedAt = when
				}
				if err := helpInsertRequest(tx, one); err != nil {
					return err
				}
				ids = append(ids, one.ID)
			}
			// Last, so only a request that would stand spends an allowance.
			if !entered && !middleware.HelpRequestRateLimit(r) {
				return errHelpRefused{http.StatusTooManyRequests, "You have asked several times just now. Try again in an hour."}
			}
			return nil
		}) {
			return
		}
		audit := map[string]any{"node_id": p.ID, "kind_id": req.KindID, "area_id": areaID, "entered": entered, "for_patch": req.ForPatch}
		if groupID != nil {
			audit["group_id"], audit["count"] = *groupID, len(ids)
		}
		auth.LogAuditEventJSON(db, user.ID, "help.request_create", "help_request", ids[0], audit, clientIP(r))
		notifyHelpRequestReceived(db, p, ids[0], user.ID, entered, len(ids))

		outs := make([]helpRequestOut, 0, len(ids))
		for _, id := range ids {
			out, found, err := helpRequestOf(db, user.ID, id, false)
			if err != nil || !found {
				log.Printf("help request %s: read back: %v", id, err)
				http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
				return
			}
			outs = append(outs, out)
		}
		if groupID != nil {
			writeHelpJSON(w, http.StatusCreated, map[string]any{"group_id": *groupID, "requests": outs})
			return
		}
		writeHelpJSON(w, http.StatusCreated, outs[0])
	}
}

// helpRequestStates are the states a list may ask for.
var helpRequestStates = []string{"received", "open", "given", "confirmed", "declined", "withdrawn"}

// ListHelpRequests handles GET /api/v1/nodes/{slug}/help/requests: the
// requests the caller coordinates, by helpRequestViewSQL, paged. state is
// one state (received, the default) or all; kind narrows it to one kind;
// mine=1 to the requests the caller took down or reviewed. counts says how
// many of each state the caller coordinates under the same kind and mine.
// Waiting states (received, open, given) run oldest first, the rest newest
// first.
func ListHelpRequests(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, _, ok := helpRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		query := r.URL.Query()
		state := query.Get("state")
		if state == "" {
			state = "received"
		}
		known := state == "all"
		for _, s := range helpRequestStates {
			known = known || s == state
		}
		if !known {
			writeJSONError(w, http.StatusBadRequest, "state is received, open, given, confirmed, declined, withdrawn or all")
			return
		}
		after, limit := parsePaginationParams(r)

		where := ` WHERE r.node_id = ? AND ` + helpRequestViewSQL() + ` = 'coordinating'`
		args := []any{user.ID, nodeID}
		if kind := query.Get("kind"); kind != "" {
			where += ` AND r.kind_id = ?`
			args = append(args, kind)
		}
		if m := query.Get("mine"); m == "1" || m == "true" {
			where += ` AND (r.entered_by = hme.id OR r.reviewed_by = hme.id)`
		}

		counts := map[string]int{}
		for _, s := range helpRequestStates {
			counts[s] = 0
		}
		rows, err := db.Query(`SELECT r.state, COUNT(*)`+helpRequestFromSQL+where+` GROUP BY r.state`, args...)
		if err == nil {
			for rows.Next() {
				var s string
				var n int
				if err = rows.Scan(&s, &n); err != nil {
					break
				}
				counts[s] = n
			}
			if err == nil {
				err = rows.Err()
			}
			_ = rows.Close()
		}
		if err != nil {
			log.Printf("help requests of %s: count: %v", nodeID, err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}

		desc := state != "received" && state != "open" && state != "given"
		list := helpRequestSelect() + where
		if state != "all" {
			list += ` AND r.state = ?`
			args = append(args, state)
		}
		if after != "" {
			if at, id, ok := decodeCursor(after); ok {
				list += ` AND ` + keysetCondition("r.created_at", "r.id", desc)
				args = append(args, at, at, id)
			}
		}
		order := ` ORDER BY r.created_at, r.id`
		if desc {
			order = ` ORDER BY r.created_at DESC, r.id DESC`
		}
		args = append(args, limit+1)
		found, err := scanHelpRequests(db, list+order+` LIMIT ?`, args...)
		if err != nil {
			log.Printf("help requests of %s: %v", nodeID, err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		next := ""
		if len(found) > limit {
			next = encodeCursor(found[limit-1].out.CreatedAt, found[limit-1].out.ID)
			found = found[:limit]
		}
		items := make([]helpRequestOut, 0, len(found))
		for _, row := range found {
			out, err := helpShape(db, row, "", false)
			if err != nil {
				log.Printf("help requests of %s: shape: %v", nodeID, err)
				http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
				return
			}
			items = append(items, out)
		}
		writeHelpJSON(w, http.StatusOK, map[string]any{
			"items":       items,
			"next_cursor": next,
			"counts":      counts,
		})
	}
}

// ListMyHelpRequests handles GET /api/v1/nodes/{slug}/help/requests/mine:
// for an active member or admin of the patch, the requests they asked for
// themselves (asked, each read as their own) and the ones they were put on
// (helping, each read as offered until they accept, as helping after, and
// as helped once they gave it or it closed).
// Not paged: each list is the newest maxHelpMine, and *_truncated says
// whether there were more.
func ListMyHelpRequests(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		p, ok := helpPatchOf(db, r.PathValue("slug"))
		if !ok {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		if member, _ := helpStanding(db, user.ID, p.ID); !member {
			writeJSONError(w, http.StatusForbidden, "This is for members of the patch.")
			return
		}
		read := func(cond string, as func(helpRequestRow) string) ([]helpRequestOut, bool, error) {
			rows, err := scanHelpRequests(db, helpRequestSelect()+` WHERE r.node_id = ? AND `+cond+
				` ORDER BY r.created_at DESC, r.id DESC LIMIT ?`, user.ID, p.ID, maxHelpMine+1)
			if err != nil {
				return nil, false, err
			}
			more := len(rows) > maxHelpMine
			if more {
				rows = rows[:maxHelpMine]
			}
			out := make([]helpRequestOut, 0, len(rows))
			for _, row := range rows {
				o, err := helpShape(db, row, as(row), false)
				if err != nil {
					return nil, false, err
				}
				out = append(out, o)
			}
			return out, more, nil
		}
		asked, askedMore, err := read(`hr.user_id = hme.id`, func(helpRequestRow) string { return helpViewOwn })
		var helping []helpRequestOut
		var helpingMore bool
		if err == nil {
			helping, helpingMore, err = read(
				`EXISTS (SELECT 1 FROM help_request_helpers mh WHERE mh.request_id = r.id AND mh.user_id = hme.id)`,
				func(row helpRequestRow) string {
					// The gate's helper view stands. A coordinator who is
					// also on it reads it here as a volunteer would.
					switch {
					case row.out.View != helpViewCoordinating:
						return ""
					case !row.accepted:
						return helpViewOffered
					case row.given || helpClosedStates[row.out.State]:
						return helpViewHelped
					}
					return helpViewHelping
				})
		}
		if err != nil {
			log.Printf("my help requests in %s: %v", p.ID, err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		writeHelpJSON(w, http.StatusOK, map[string]any{
			"asked":             asked,
			"helping":           helping,
			"limit":             maxHelpMine,
			"asked_truncated":   askedMore,
			"helping_truncated": helpingMore,
		})
	}
}

// GetHelpRequest handles GET /api/v1/help/requests/{id}: the request as the
// caller may read it (helpRequestViewSQL). A request they may not read is
// the same 404 as one that does not exist.
func GetHelpRequest(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		out, found, err := helpRequestOf(db, user.ID, r.PathValue("id"), true)
		if err != nil {
			log.Printf("help request %s: %v", r.PathValue("id"), err)
			http.Error(w, `{"error":"failed to load"}`, http.StatusInternalServerError)
			return
		}
		if !found {
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
			return
		}
		writeHelpJSON(w, http.StatusOK, out)
	}
}
