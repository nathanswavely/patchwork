package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/mail"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// A patch can be joined by a link or an emailed invitation
// (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md).
//
// docs/adr/098's invitation asks one person with an account, by username.
// These are the two ways to ask somebody whose handle the admin does not
// know, or who has no account yet: a link the admin shares, and a link the
// quilt mails to an address. Three rules hold for both.
//
// Neither admits anybody. A link opens a page; the membership is made when a
// signed-in person presses Join there, through acceptInvitedRow, the one
// write that makes a member out of an invitation. A GET spends nothing, so a
// mail scanner that fetches the link first changes nothing
// (docs/adr/2026-09-28-a-link-knows-where-it-was-asked-for.md).
//
// Neither makes an account. Signing in or signing up is the quilt's own
// door, so on a quilt that takes new accounts by invitation only
// (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md)
// a patch's link admits people who already have an account and nobody else.
//
// Neither carries a role. Everybody arrives a member; making an admin stays
// a separate act, by whatever mechanism the patch's leadership model names.
//
// The admin side checks the room exactly as invitations.go does
// (invitationRoom): an active admin of this patch, and one 404 for everybody
// else, an instance admin with no role here included.

// PatchInviteSendMail is the relay, injectable for tests the way
// IntroSendMail and ClaimSendMail are.
var PatchInviteSendMail func(cfg config.SMTP, to []string, msg []byte) error = mail.Send

const (
	patchInviteLink  = "link"
	patchInviteEmail = "email"

	// defaultPatchInviteDays is what a link lasts when the admin does not
	// say. An emailed invitation always lasts this long.
	defaultPatchInviteDays = 7
	// maxPatchInviteEmailsPerRequest is how many addresses one press of
	// Send may carry.
	maxPatchInviteEmailsPerRequest = 10
	// maxOpenPatchInviteEmails is how many unanswered emailed invitations a
	// patch may hold at once. A list of invitations is not a mailing list.
	maxOpenPatchInviteEmails = 50
)

// patchInviteDays is every lifetime a link may be given. There is no
// "never": a link nobody remembers making is a door nobody is watching.
var patchInviteDays = map[int]bool{1: true, 7: true, 30: true}

type patchInviteLinkJSON struct {
	Token     string            `json:"token"`
	Path      string            `json:"path"`
	ExpiresAt string            `json:"expires_at"`
	CreatedAt string            `json:"created_at"`
	UseCount  int               `json:"use_count"`
	CreatedBy invitationInviter `json:"created_by"`
}

type patchInviteEmailJSON struct {
	ID        string            `json:"id"`
	Email     string            `json:"email"`
	SentAt    string            `json:"sent_at"`
	ExpiresAt string            `json:"expires_at"`
	InvitedBy invitationInviter `json:"invited_by"`
}

// sweepPatchInvites deletes what has expired on one patch. Run on every
// admin read and write here, so an expired row is never listed and an
// address is not kept past the invitation it was given for.
func sweepPatchInvites(db *database.DB, nodeID string) {
	_, _ = db.Exec("DELETE FROM patch_invites WHERE node_id = ? AND expires_at <= ?", nodeID, clock.Now())
}

func loadPatchInviteLink(db *database.DB, nodeID string) *patchInviteLinkJSON {
	var l patchInviteLinkJSON
	err := db.QueryRow(`SELECT COALESCE(i.token,''), i.expires_at, i.created_at, i.use_count,
			i.created_by, `+usernameExpr("u")+`, `+patchNameExpr("u", "i.node_id")+`
		FROM patch_invites i JOIN users u ON u.id = i.created_by
		WHERE i.node_id = ? AND i.kind = 'link' AND i.expires_at > ?`, nodeID, clock.Now(),
	).Scan(&l.Token, &l.ExpiresAt, &l.CreatedAt, &l.UseCount, &l.CreatedBy.ID, &l.CreatedBy.Username, &l.CreatedBy.DisplayName)
	if err != nil || l.Token == "" {
		return nil
	}
	l.Path = weblink.PatchInvite(l.Token)
	return &l
}

func loadPatchInviteEmails(db *database.DB, nodeID string) []patchInviteEmailJSON {
	out := []patchInviteEmailJSON{}
	rows, err := db.Query(`SELECT i.id, i.email, COALESCE(i.sent_at, i.created_at), i.expires_at,
			i.created_by, `+usernameExpr("u")+`, `+patchNameExpr("u", "i.node_id")+`
		FROM patch_invites i JOIN users u ON u.id = i.created_by
		WHERE i.node_id = ? AND i.kind = 'email' AND i.expires_at > ?
		ORDER BY COALESCE(i.sent_at, i.created_at) ASC, i.id ASC`, nodeID, clock.Now())
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var e patchInviteEmailJSON
		if err := rows.Scan(&e.ID, &e.Email, &e.SentAt, &e.ExpiresAt, &e.InvitedBy.ID, &e.InvitedBy.Username, &e.InvitedBy.DisplayName); err == nil {
			out = append(out, e)
		}
	}
	return out
}

func writePatchInvites(w http.ResponseWriter, db *database.DB, cfg *config.Config, nodeID string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"link":          loadPatchInviteLink(db, nodeID),
		"emails":        loadPatchInviteEmails(db, nodeID),
		"email_enabled": cfg.SMTP.Configured(),
	})
}

// patchTakesInvites says whether this patch can start a new way in. An
// unclaimed patch has no members to join, and a patch that has moved starts
// no new relationships (docs/adr/090).
func patchTakesInvites(db *database.DB, w http.ResponseWriter, nodeID string) bool {
	var status string
	var removed sql.NullString
	if err := db.QueryRow("SELECT status, removed_at FROM nodes WHERE id = ?", nodeID).Scan(&status, &removed); err != nil || status != "active" || removed.Valid {
		http.Error(w, `{"error":"this patch cannot invite members"}`, http.StatusConflict)
		return false
	}
	if moved := nodeMovedTo(db, nodeID); moved != "" {
		writeMovedAway(w, moved)
		return false
	}
	return true
}

// ListPatchInvites handles GET /api/v1/nodes/{slug}/invites: the patch's
// link, if it has one, and its unanswered emailed invitations. Deliberately
// unpaged: there is one link, and the emails are capped at
// maxOpenPatchInviteEmails.
func ListPatchInvites(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := invitationRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		sweepPatchInvites(db, nodeID)
		writePatchInvites(w, db, cfg, nodeID, http.StatusOK)
	}
}

// SetPatchInviteLink handles PUT /api/v1/nodes/{slug}/invite-link. It makes
// the patch's link, and where one exists replaces it: the old link stops
// working at once, which is the only way a link that has travelled too far
// is ever taken back.
func SetPatchInviteLink(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := invitationRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		if !patchTakesInvites(db, w, nodeID) {
			return
		}
		var req struct {
			Days int `json:"days"`
		}
		// An empty body is the default lifetime.
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Days == 0 {
			req.Days = defaultPatchInviteDays
		}
		if !patchInviteDays[req.Days] {
			http.Error(w, `{"error":"days must be 1, 7 or 30"}`, http.StatusBadRequest)
			return
		}
		token, err := auth.NewPatchInviteToken()
		if err != nil {
			http.Error(w, `{"error":"failed to make the link"}`, http.StatusInternalServerError)
			return
		}
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to make the link"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()
		res, err := tx.Exec("DELETE FROM patch_invites WHERE node_id = ? AND kind = 'link'", nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to make the link"}`, http.StatusInternalServerError)
			return
		}
		replaced, _ := res.RowsAffected()
		id := auth.NewUUIDv7()
		if _, err := tx.Exec(
			"INSERT INTO patch_invites (id, node_id, kind, token, token_hash, created_by, expires_at) VALUES (?, ?, 'link', ?, ?, ?, ?)",
			id, nodeID, token, auth.HashToken(token), user.ID, clock.Format(time.Now().AddDate(0, 0, req.Days)),
		); err != nil {
			http.Error(w, `{"error":"failed to make the link"}`, http.StatusInternalServerError)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, `{"error":"failed to make the link"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "patch_invite.link_set", "node", nodeID,
			map[string]any{"invite_id": id, "days": req.Days, "replaced": replaced > 0}, clientIP(r))
		sweepPatchInvites(db, nodeID)
		writePatchInvites(w, db, cfg, nodeID, http.StatusOK)
	}
}

// EndPatchInviteLink handles DELETE /api/v1/nodes/{slug}/invite-link: the
// link is turned off. Nobody who joined by it is affected. Answers 200
// whether or not there was a link, since off is off.
func EndPatchInviteLink(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := invitationRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		res, err := db.Exec("DELETE FROM patch_invites WHERE node_id = ? AND kind = 'link'", nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to turn the link off"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n > 0 {
			auth.LogAuditEventJSON(db, user.ID, "patch_invite.link_end", "node", nodeID, map[string]any{}, clientIP(r))
		}
		sweepPatchInvites(db, nodeID)
		writePatchInvites(w, db, cfg, nodeID, http.StatusOK)
	}
}

// SendPatchInviteEmails handles POST /api/v1/nodes/{slug}/invite-emails.
//
// Each address gets a link of its own that works once. The message is fixed
// (patchInviteMail): an admin chooses who hears from the quilt and never
// what the quilt says, because this is mail to somebody who has not asked
// for any, sent under the quilt's name.
//
// The answer is the same for every address, account or no account: the
// route never looks one up, so it cannot be asked whether an address is
// registered here. An address already holding an open invitation is sent a
// fresh link and the old one stops working; that is also how an invitation
// is sent again.
func SendPatchInviteEmails(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := invitationRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		if !cfg.SMTP.Configured() {
			http.Error(w, `{"error":"this quilt cannot send email: share the invite link instead"}`, http.StatusConflict)
			return
		}
		if !patchTakesInvites(db, w, nodeID) {
			return
		}
		var req struct {
			Emails []string `json:"emails"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		seen := map[string]bool{}
		addresses := []string{}
		for _, raw := range req.Emails {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			email, err := auth.NormalizeEmail(raw)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, "\""+strings.TrimSpace(raw)+"\" is not an email address")
				return
			}
			if !seen[email] {
				seen[email] = true
				addresses = append(addresses, email)
			}
		}
		if len(addresses) == 0 {
			http.Error(w, `{"error":"at least one email address is required"}`, http.StatusBadRequest)
			return
		}
		if len(addresses) > maxPatchInviteEmailsPerRequest {
			http.Error(w, `{"error":"at most 10 addresses at a time"}`, http.StatusBadRequest)
			return
		}

		sweepPatchInvites(db, nodeID)
		// The cap counts what will be open afterwards: addresses already
		// invited are replaced, not added.
		open := map[string]bool{}
		rows, err := db.Query("SELECT email FROM patch_invites WHERE node_id = ? AND kind = 'email'", nodeID)
		if err == nil {
			for rows.Next() {
				var e string
				if rows.Scan(&e) == nil {
					open[e] = true
				}
			}
			_ = rows.Close()
		}
		fresh := 0
		for _, a := range addresses {
			if !open[a] {
				fresh++
			}
		}
		if len(open)+fresh > maxOpenPatchInviteEmails {
			http.Error(w, `{"error":"this patch has too many unanswered email invitations: take some back first"}`, http.StatusConflict)
			return
		}
		// One mail per address, so the ration is spent per address.
		for range addresses {
			if !middleware.PatchInviteEmailRateLimit(r) {
				http.Error(w, `{"error":"too many invitations sent: try again later"}`, http.StatusTooManyRequests)
				return
			}
		}

		var nodeSlug, nodeName string
		_ = db.QueryRow("SELECT slug, name FROM nodes WHERE id = ?", nodeID).Scan(&nodeSlug, &nodeName)
		inviter := personNameIn(db, user, nodeID)
		quilt := settings.EffectiveName(db, cfg)
		expires := time.Now().AddDate(0, 0, defaultPatchInviteDays)

		sent := 0
		for _, email := range addresses {
			token, err := auth.NewPatchInviteToken()
			if err != nil {
				continue
			}
			id := auth.NewUUIDv7()
			now := clock.Now()
			if _, err := db.Exec(`INSERT INTO patch_invites (id, node_id, kind, token_hash, email, created_by, sent_at, expires_at)
				VALUES (?, ?, 'email', ?, ?, ?, ?, ?)
				ON CONFLICT(node_id, email) WHERE kind = 'email' DO UPDATE SET
					token_hash = excluded.token_hash, created_by = excluded.created_by,
					sent_at = excluded.sent_at, expires_at = excluded.expires_at`,
				id, nodeID, auth.HashToken(token), email, user.ID, now, clock.Format(expires),
			); err != nil {
				continue
			}
			subject, body := patchInviteMail(inviter, nodeName, quilt, quiltURL(cfg)+weblink.PatchInvite(token), expires)
			if err := sendPatchInviteMail(cfg, email, subject, body); err != nil {
				// A link nobody received is not an invitation.
				_, _ = db.Exec("DELETE FROM patch_invites WHERE node_id = ? AND kind = 'email' AND email = ?", nodeID, email)
				continue
			}
			sent++
		}
		// The addresses stay out of the audit log: instance admins read it,
		// and who a patch wrote to is the patch's own business.
		auth.LogAuditEventJSON(db, user.ID, "patch_invite.email_send", "node", nodeID,
			map[string]any{"count": sent}, clientIP(r))
		if sent == 0 {
			http.Error(w, `{"error":"the email could not be sent"}`, http.StatusBadGateway)
			return
		}
		writePatchInvites(w, db, cfg, nodeID, http.StatusCreated)
	}
}

// patchInviteMail is the whole message, and the only one. Plain text, like
// an intro (sendIntroMail): a note, with nothing in it the admin typed.
func patchInviteMail(inviter, patchName, quiltName, link string, expires time.Time) (subject, body string) {
	subject = inviter + " invited you to join " + patchName
	body = inviter + " invited you to join " + patchName + " on " + quiltName + ".\n\n" +
		"Open this link to see the invitation:\n" + link + "\n\n" +
		"You'll be asked to sign in or make an account first, and you join only if you choose to. " +
		"The link works once and stops working on " + expires.UTC().Format("January 2, 2006") + ".\n\n" +
		"If you weren't expecting this, you can ignore it. Nothing happens unless you open the link and join."
	return subject, body
}

func sendPatchInviteMail(cfg *config.Config, to, subject, body string) error {
	var sb strings.Builder
	sb.WriteString("From: " + cfg.SMTP.From + "\r\n")
	sb.WriteString("To: " + to + "\r\n")
	sb.WriteString("Subject: " + strings.ReplaceAll(strings.ReplaceAll(subject, "\r", ""), "\n", " ") + "\r\n")
	sb.WriteString("Content-Type: text/plain; charset=UTF-8\r\nMIME-Version: 1.0\r\n\r\n")
	sb.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return PatchInviteSendMail(cfg.SMTP, []string{to}, []byte(sb.String()))
}

// RescindPatchInviteEmail handles DELETE
// /api/v1/nodes/{slug}/invite-emails/{id}: an emailed invitation nobody has
// used is taken back, and the address goes with it.
func RescindPatchInviteEmail(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, ok := invitationRoom(db, w, user, r.PathValue("slug"))
		if !ok {
			return
		}
		res, err := db.Exec("DELETE FROM patch_invites WHERE id = ? AND node_id = ? AND kind = 'email'", r.PathValue("id"), nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to take the invitation back"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			http.Error(w, `{"error":"no invitation to take back"}`, http.StatusNotFound)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "patch_invite.email_rescind", "node", nodeID, map[string]any{}, clientIP(r))
		sweepPatchInvites(db, nodeID)
		writePatchInvites(w, db, cfg, nodeID, http.StatusOK)
	}
}

// patchInvite is one usable row, found by the token in a link.
type patchInvite struct {
	ID        string
	NodeID    string
	Kind      string
	CreatedBy string
	ExpiresAt string
}

// findPatchInvite resolves a raw token to a row that still works. Unknown,
// expired, turned off and already used are one answer, false: the page has
// one sentence for all four and the endpoint is not an oracle for which.
func findPatchInvite(q interface {
	QueryRow(string, ...any) *sql.Row
}, rawToken string) (patchInvite, bool) {
	var inv patchInvite
	if rawToken == "" {
		return inv, false
	}
	err := q.QueryRow(`SELECT i.id, i.node_id, i.kind, i.created_by, i.expires_at
		FROM patch_invites i JOIN nodes n ON n.id = i.node_id
		WHERE i.token_hash = ? AND i.expires_at > ? AND n.status = 'active' AND n.removed_at IS NULL`,
		auth.HashToken(rawToken), clock.Now(),
	).Scan(&inv.ID, &inv.NodeID, &inv.Kind, &inv.CreatedBy, &inv.ExpiresAt)
	return inv, err == nil
}

// viewerStandingForInvite is what the page needs to know about a signed-in
// reader: "member" (nothing to accept), "banned" (the link will refuse
// them), or "" for everyone the Join button is for.
func viewerStandingForInvite(db *database.DB, user *model.User, nodeID string) string {
	if user == nil {
		return ""
	}
	var status, role string
	if err := db.QueryRow("SELECT status, role FROM memberships WHERE user_id = ? AND node_id = ?", user.ID, nodeID).Scan(&status, &role); err != nil {
		return ""
	}
	switch {
	case status == "banned":
		return "banned"
	case status == "active" && role != "follower":
		return "member"
	}
	return ""
}

// GetPatchInvite handles GET /api/v1/patch-invites/{token}: what the page a
// link opens says. Public, because the reader usually has no session yet,
// and it spends nothing. It names the patch even where the patch is private:
// holding the link is having been told.
func GetPatchInvite(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		inv, ok := findPatchInvite(db, r.PathValue("token"))
		if !ok {
			http.Error(w, `{"error":"this invite link no longer works"}`, http.StatusNotFound)
			return
		}
		var slug, name, memberList, movedTo string
		var members int
		_ = db.QueryRow(`SELECT n.slug, n.name, n.public_member_list, COALESCE(n.moved_to,''),
				(SELECT COUNT(*) FROM memberships m WHERE m.node_id = n.id AND m.status = 'active' AND m.role IN ('member','admin'))
			FROM nodes n WHERE n.id = ?`, inv.NodeID).Scan(&slug, &name, &memberList, &movedTo, &members)
		var inviter string
		_ = db.QueryRow("SELECT "+patchNameExpr("u", "?")+" FROM users u WHERE u.id = ?", inv.NodeID, inv.CreatedBy).Scan(&inviter)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"kind":       inv.Kind,
			"expires_at": inv.ExpiresAt,
			"invited_by": inviter,
			"node": map[string]any{
				"slug":               slug,
				"name":               name,
				"member_count":       members,
				"public_member_list": memberList,
				"moved_to":           movedTo,
			},
			"viewer_standing": viewerStandingForInvite(db, middleware.UserFromContext(r.Context()), inv.NodeID),
		})
	}
}

// AcceptPatchInvite handles POST /api/v1/patch-invites/{token}/accept: the
// signed-in caller joins the patch the link is for.
//
// It is an invitation answered in one step. Whatever row the person holds is
// first made to carry an open invitation, exactly as InviteMember would have
// written it, and then acceptInvitedRow makes the member, so a join by link
// goes through the one write every accepted invitation goes through:
// joined_at, the patch's trust grant dropped, the admins told.
//
// It skips approval on an approval-required patch, and that is the point: an
// admin handed out the link, which is the admin's answer given in advance.
// A request already waiting is answered by it. A ban is not: a link is never
// a quieter way back in than reinstating somebody.
func AcceptPatchInvite(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		var req struct {
			Visible *bool `json:"visible"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()

		inv, ok := findPatchInvite(tx, r.PathValue("token"))
		if !ok {
			http.Error(w, `{"error":"this invite link no longer works"}`, http.StatusNotFound)
			return
		}
		var nodeSlug, moved string
		if err := tx.QueryRow("SELECT slug, COALESCE(moved_to, '') FROM nodes WHERE id = ?", inv.NodeID).Scan(&nodeSlug, &moved); err != nil {
			http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
			return
		}
		if moved != "" {
			writeMovedAway(w, moved)
			return
		}

		var memID, status, role string
		var invited bool
		err = tx.QueryRow(
			"SELECT m.id, m.status, m.role, "+openInvitation("m")+" FROM memberships m WHERE m.user_id = ? AND m.node_id = ?",
			user.ID, inv.NodeID,
		).Scan(&memID, &status, &role, &invited)
		var expectedStatus string
		switch {
		case err == nil && status == "banned":
			var until string
			_ = tx.QueryRow("SELECT COALESCE(banned_until,'') FROM memberships WHERE id = ?", memID).Scan(&until)
			writeJSONError(w, http.StatusForbidden, "You're banned from this patch"+banEndPhrase(until)+".")
			return
		case err == nil && status == "active" && role != "follower":
			// Already in. Nothing is spent, so an emailed link opened by
			// somebody who had joined another way is still there to forward
			// to nobody: it stays single-use for whoever uses it.
			writeJSONStatus(w, http.StatusOK, map[string]any{"status": "active", "membership_id": memID, "slug": nodeSlug, "already_member": true})
			return
		case err == nil && invited:
			// Asked by username as well. The one answer covers both.
			expectedStatus = status
		case err == nil && status == "active":
			// A follower: the invitation sits beside the follow
			// (docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md).
			_, err = tx.Exec("UPDATE memberships SET invited_at = ?, invited_by = ? WHERE id = ?", clock.Now(), inv.CreatedBy, memID)
			expectedStatus = "active"
		case err == nil:
			// 'left', or 'pending': a request the link answers.
			_, err = tx.Exec(
				"UPDATE memberships SET role = 'member', status = 'invited', invited_by = ?, invited_at = ?, joined_at = ? WHERE id = ?",
				inv.CreatedBy, clock.Now(), clock.Now(), memID,
			)
			expectedStatus = "invited"
		case errors.Is(err, sql.ErrNoRows):
			memID = auth.NewUUIDv7()
			_, err = tx.Exec(
				"INSERT INTO memberships (id, user_id, node_id, role, status, invited_by, invited_at) VALUES (?, ?, ?, 'member', 'invited', ?, ?)",
				memID, user.ID, inv.NodeID, inv.CreatedBy, clock.Now(),
			)
			expectedStatus = "invited"
		}
		if err != nil {
			http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
			return
		}

		// An emailed link works once. Claiming it inside the same transaction
		// ensures a lost race, rescind, or downstream write failure rolls back
		// cleanly without burning the invite or disturbing any existing row.
		if inv.Kind == patchInviteEmail {
			res, err := tx.Exec("DELETE FROM patch_invites WHERE id = ? AND expires_at > ?", inv.ID, clock.Now())
			if err != nil {
				http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
				return
			}
			n, err := res.RowsAffected()
			if err != nil {
				http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
				return
			}
			if n == 0 {
				http.Error(w, `{"error":"this invite link no longer works"}`, http.StatusNotFound)
				return
			}
		} else {
			res, err := tx.Exec("UPDATE patch_invites SET use_count = use_count + 1 WHERE id = ? AND expires_at > ?", inv.ID, clock.Now())
			if err != nil {
				http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
				return
			}
			if n, err := res.RowsAffected(); err != nil {
				http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
				return
			} else if n == 0 {
				http.Error(w, `{"error":"this invite link no longer works"}`, http.StatusNotFound)
				return
			}
		}

		// Hidden first, then joined (setJoinVisibilityTx).
		visChanged, err := setJoinVisibilityTx(tx, memID, req.Visible)
		if err != nil {
			http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
			return
		}
		wasFollower, err := acceptInvitedRowTx(tx, memID, expectedStatus)
		if err != nil {
			http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, `{"error":"failed to join"}`, http.StatusInternalServerError)
			return
		}

		if visChanged {
			auth.LogAuditEvent(db, user.ID, "membership.visibility", "membership", memID, `{"at":"join"}`, clientIP(r))
		}
		recordAcceptedInviteSideEffects(db, r, user, memID, inv.NodeID, wasFollower)
		// A request this answered should stop ringing the admins' bell.
		notifications.ClearMembershipRequest(db, memID)
		auth.LogAuditEventJSON(db, user.ID, "membership.join_by_invite", "membership", memID,
			map[string]any{"kind": inv.Kind, "invite_id": inv.ID}, clientIP(r))
		writeJSONStatus(w, http.StatusOK, map[string]any{"status": "active", "membership_id": memID, "slug": nodeSlug})
	}
}
