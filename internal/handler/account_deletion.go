package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/mail"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// Self-serve account deletion (docs/adr/086).
//
// "Delete my account" cannot mean `DELETE FROM users` here. Most foreign keys
// into users(id) are RESTRICT, and they are RESTRICT for a reason: votes,
// proposals, attestations and notices are a community's record of what it
// decided, and a tally that quietly loses a voter is not a record anybody can
// audit. So deletion erases the person and keeps the acts — the row survives
// as a tombstone with every identity column emptied, `deleted_at` set, and
// the username retired rather than freed.

// soleAdminPatch is a patch the person cannot walk out of: they are its only
// active admin, and no succession would fire to replace them.
type soleAdminPatch struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// soleAdminBlockers lists the patches that stand between this person and
// deleting their account.
//
// It is the same floor `LeaveNode` enforces, applied to every patch at once:
// deleting an account is leaving all of them. A maintainer patch with a
// designated successor is not a blocker, because on that patch leaving is
// precisely what hands it over (docs/adr/051) — refusing there would make the
// account-deletion rule stricter than the leave rule for no reason anybody
// could explain.
//
// A suspended or pending membership is not an admin present: the point of the
// count is "is there somebody who can run this patch tomorrow", and a
// suspended account cannot sign in.
func soleAdminBlockers(q sqlExecutor, userID string) ([]soleAdminPatch, error) {
	rows, err := q.Query(`
		SELECT n.id, n.slug, n.name
		FROM memberships m
		JOIN nodes n ON n.id = m.node_id
		WHERE m.user_id = ? AND m.role = 'admin' AND m.status = 'active'
		  AND n.removed_at IS NULL AND n.status != 'archived'
		  AND (
		    SELECT COUNT(*) FROM memberships om
		    JOIN users ou ON ou.id = om.user_id
		    WHERE om.node_id = n.id AND om.role = 'admin' AND om.status = 'active'
		      AND ou.suspended_at IS NULL AND ou.deleted_at IS NULL
		  ) <= 1
		ORDER BY n.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type candidate struct{ id, slug, name string }
	var candidates []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.slug, &c.name); err != nil {
			return nil, err
		}
		candidates = append(candidates, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	blockers := []soleAdminPatch{}
	for _, c := range candidates {
		if leadershipModelQ(q, c.id) == "maintainer" {
			if s := designatedSuccessorQ(q, c.id); s != "" && s != userID {
				continue
			}
		}
		blockers = append(blockers, soleAdminPatch{Slug: c.slug, Name: c.name})
	}
	return blockers, nil
}

// otherInstanceAdmins counts instance admins other than this one who could
// still administer the instance tomorrow.
func otherInstanceAdmins(q sqlExecutor, userID string) (int, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM users
	             WHERE role = 'admin' AND id != ? AND suspended_at IS NULL AND deleted_at IS NULL`,
		userID).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n, nil
}

// DeleteMyAccount handles DELETE /api/v1/users/me (docs/adr/086).
//
// Step-up gated on the route, the way the other irreversible actions are
// (docs/adr/017), and confirmed by typing the username. There is no grace
// window: the step-up assertion is what stands between a stolen cookie and
// this button, and a cancel link would only be as good as the mailbox it
// arrived in.
func DeleteMyAccount(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			ConfirmUsername string `json:"confirm_username"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if strings.TrimSpace(req.ConfirmUsername) != user.Username {
			http.Error(w, `{"error":"type your username exactly to confirm"}`, http.StatusBadRequest)
			return
		}

		// Run sole-admin checks, required maintainer succession handovers, and
		// account erasure atomically inside one BEGIN IMMEDIATE transaction so
		// two co-admins racing to delete cannot empty a council or instance,
		// and a failed handover aborts before erasure.
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to delete your account"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()

		blockers, err := soleAdminBlockers(tx, user.ID)
		if err != nil {
			http.Error(w, `{"error":"failed to check your patches"}`, http.StatusInternalServerError)
			return
		}
		if len(blockers) > 0 {
			writeJSONStatus(w, http.StatusConflict, map[string]interface{}{
				"error":   "hand these patches to somebody else first — you are their only admin",
				"code":    "sole_admin",
				"patches": blockers,
			})
			return
		}

		if user.Role == "admin" {
			others, err := otherInstanceAdmins(tx, user.ID)
			if err != nil {
				http.Error(w, `{"error":"failed to check your patches"}`, http.StatusInternalServerError)
				return
			}
			if others == 0 {
				writeJSONStatus(w, http.StatusConflict, map[string]interface{}{
					"error": "you are the only admin of this quilt — make somebody else an admin first",
					"code":  "last_instance_admin",
				})
				return
			}
		}

		// Read what deletion is about to erase, while it is still there: the
		// address the confirmation goes to, the actor the fediverse knows,
		// and the inboxes that need telling.
		var (
			email       sql.NullString
			apID        sql.NullString
			displayName string
		)
		if err := tx.QueryRow(
			`SELECT email, ap_id, display_name FROM users WHERE id = ?`, user.ID,
		).Scan(&email, &apID, &displayName); err != nil {
			http.Error(w, `{"error":"failed to load your account"}`, http.StatusInternalServerError)
			return
		}
		followerInboxes := actorFollowerInboxes(tx, user.ID)
		remoteFollowed := remoteFollowTargets(tx, user.ID)

		// Succession first, inside the same transaction as eraseAccount: on a
		// maintainer patch with a named successor, leaving is the handover
		// (docs/adr/051). If a required handover fails (e.g., successor left
		// or was banned), abort before erasing the account.
		handovers, err := maintainerHandovers(tx, user.ID)
		if err != nil {
			http.Error(w, `{"error":"failed to check your patches"}`, http.StatusInternalServerError)
			return
		}
		type completedHandover struct{ nodeID, slug, successorID string }
		var completed []completedHandover
		for _, s := range handovers {
			successorID, ok := succeedOnDepartureTx(tx, s.id, user.ID)
			if ok {
				completed = append(completed, completedHandover{nodeID: s.id, slug: s.slug, successorID: successorID})
				continue
			}
			if s.soleAdmin && leadershipModelQ(tx, s.id) == "maintainer" {
				writeJSONStatus(w, http.StatusConflict, map[string]interface{}{
					"error":   "hand these patches to somebody else first — you are their only admin",
					"code":    "sole_admin",
					"patches": []soleAdminPatch{{Slug: s.slug, Name: s.name}},
				})
				return
			}
		}

		if err := eraseAccount(tx, user.ID); err != nil {
			log.Printf("account deletion: erase %s: %v", user.ID, err)
			http.Error(w, `{"error":"failed to delete your account"}`, http.StatusInternalServerError)
			return
		}
		if err := tx.Commit(); err != nil {
			log.Printf("account deletion: commit %s: %v", user.ID, err)
			http.Error(w, `{"error":"failed to delete your account"}`, http.StatusInternalServerError)
			return
		}

		for _, h := range completed {
			recordSuccessionSideEffects(db, r, h.nodeID, h.slug, user.ID, h.successorID)
		}

		// Send confirmation only after erasure has committed (using the
		// address captured before erasure).
		sendDeletionConfirmation(db, cfg, displayName, user.Username, email.String)

		// Audited under the user namespace the person's own actions use
		// (user.logout, membership.leave), with the acting user recorded:
		// audit_log.user_id is ON DELETE SET NULL and the row is not deleted,
		// so the entry keeps pointing at the tombstone it describes.
		auth.LogAuditEventJSON(db, user.ID, "user.deleted", "user", user.ID,
			map[string]any{"username": user.Username}, clientIP(r))

		// Federation, after the erase so a delivery failure cannot leave a
		// half-deleted account behind. Both directions: tell the servers that
		// followed this person, and stop following on their behalf.
		if cfg != nil && cfg.Federation.Enabled {
			if apID.Valid && apID.String != "" {
				del := ap.BuildDeleteActor(apID.String)
				for _, inbox := range followerInboxes {
					if err := ap.QueueActivity(db, del, inbox); err != nil {
						log.Printf("account deletion: queue Delete to %s: %v", inbox, err)
					}
				}
			}
			for _, nodeAPID := range remoteFollowed {
				go relayUnfollow(db, nodeAPID)
			}
		}

		auth.ClearSessionCookie(w)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
	}
}

// writeJSONStatus writes a JSON body with a status code. The refusals here
// carry a machine-readable code and a list of patches, which http.Error's
// hand-written JSON string cannot express.
func writeJSONStatus(w http.ResponseWriter, status int, body map[string]interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// writeJSONError writes a JSON error body, marshaling msg rather than
// splicing it into a hand-built `{"error":"..."}` literal. Every error
// message here happens to be validated or fixed-set today, which is exactly
// why a hand-built literal is a landmine: the first free-text value passed
// through one produces an unescaped quote and a body that fails to parse.
func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSONStatus(w, status, map[string]interface{}{"error": msg})
}

// actorFollowerInboxes returns the remote inboxes that follow this person's
// own actor, read before the rows are deleted.
func actorFollowerInboxes(q sqlExecutor, userID string) []string {
	rows, err := q.Query(
		`SELECT remote_inbox FROM ap_followers
		 WHERE local_actor_type = 'user' AND local_actor_id = ?
		   AND remote_inbox IS NOT NULL AND remote_inbox != ''`, userID)
	if err != nil {
		return nil
	}
	defer rows.Close()

	seen := map[string]bool{}
	var inboxes []string
	for rows.Next() {
		var inbox string
		if rows.Scan(&inbox) != nil || seen[inbox] {
			continue
		}
		seen[inbox] = true
		inboxes = append(inboxes, inbox)
	}
	return inboxes
}

// remoteFollowTargets returns the remote patch actors this person follows, so
// the instance actor's relayed Follow can be withdrawn once their rows are
// gone. relayUnfollow re-counts before sending, so a patch somebody else here
// also follows keeps its Follow (docs/adr/024).
func remoteFollowTargets(q sqlExecutor, userID string) []string {
	rows, err := q.Query(`SELECT node_ap_id FROM remote_follows WHERE user_id = ?`, userID)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var targets []string
	for rows.Next() {
		var apID string
		if rows.Scan(&apID) == nil && apID != "" {
			targets = append(targets, apID)
		}
	}
	return targets
}

type handoverCandidate struct {
	id, slug, name string
	soleAdmin      bool
}

// maintainerHandovers lists the maintainer patches where this person's
// departure should promote a named successor.
func maintainerHandovers(q sqlExecutor, userID string) ([]handoverCandidate, error) {
	rows, err := q.Query(`
		SELECT n.id, n.slug, n.name,
		       (SELECT COUNT(*) FROM memberships om
		        JOIN users ou ON ou.id = om.user_id
		        WHERE om.node_id = n.id AND om.role = 'admin' AND om.status = 'active'
		          AND ou.suspended_at IS NULL AND ou.deleted_at IS NULL) <= 1
		FROM memberships m JOIN nodes n ON n.id = m.node_id
		WHERE m.user_id = ? AND m.role = 'admin' AND m.status = 'active'
		  AND n.removed_at IS NULL AND n.status != 'archived'
		  AND n.designated_successor_id IS NOT NULL`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []handoverCandidate
	for rows.Next() {
		var s handoverCandidate
		if err := rows.Scan(&s.id, &s.slug, &s.name, &s.soleAdmin); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// eraseAccount empties the person out of the tombstone and deletes every row
// that is theirs alone, in one transaction: a half-erased account is worse
// than either outcome.
//
// The three groups below are the whole decision. Emptied: identity. Deleted:
// rows that are the person and nothing else. Kept: the acts — votes, ballots,
// proposals, comments, notices, attestations, event and source authorship —
// which is why the row survives at all.
func eraseAccount(tx *sql.Tx, userID string) error {
	// Rows that are purely the person's own. Nothing here is a community
	// record: they are credentials, delivery state, preferences, and the
	// relationships that end when the person does.
	//
	// election_candidates is on this list and votes are not, which looks
	// inconsistent until you read what each row is. A ballot is a decision
	// somebody made and it stays counted. A candidacy is a standing offer to
	// serve, and an account that no longer exists cannot serve — leaving it
	// would let a tombstone win a seat.
	//
	// A pending claim goes for the same reason: it asks an admin to hand a
	// patch to somebody who will not be there to receive it. Settled claims
	// stay as the record of a review, minus the address they carried.
	//
	// The contact card goes too, and it has to be said out loud here: a card
	// is the person, never an act, so nothing about keeping the record whole
	// argues for keeping a phone number. `contact_items.user_id` is declared
	// ON DELETE CASCADE, which never fires because this deletion keeps the
	// users row as a tombstone (docs/adr/086) — the same trap seats.holder_id
	// falls into below. Deleting the memberships above already ends every
	// disclosure, since both surfaces require an active member/admin row
	// (docs/adr/083), but ending the disclosure is not erasing the value.
	purges := deletionPurges()
	for _, q := range purges {
		if _, err := tx.Exec(q, userID); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}

	// Pointers at the person held by rows that are not theirs. seats.holder_id
	// and proposals.target_user_id are declared ON DELETE SET NULL, which
	// never fires because nothing is deleted, so the schema's intent is
	// carried out here by hand. A vacated seat is the holdover case the
	// election machinery already knows how to sit out (docs/adr/051).
	nulls := []string{
		`UPDATE seats SET holder_id = NULL WHERE holder_id = ?`,
		`UPDATE proposals SET target_user_id = NULL WHERE target_user_id = ?`,
		`UPDATE nodes SET designated_successor_id = NULL WHERE designated_successor_id = ?`,
		`UPDATE attestation_names SET user_id = NULL WHERE user_id = ?`,
		// A claim's email column is contact detail for a review, not part of
		// the record of what was decided.
		`UPDATE claim_requests SET email = '', verification_token = NULL WHERE user_id = ?`,
	}
	for _, q := range nulls {
		if _, err := tx.Exec(q, userID); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}

	if err := eraseHelpOf(tx, userID); err != nil {
		return err
	}

	// The tombstone. `username` is deliberately left in place: it is the
	// UNIQUE constraint that retires the handle, so nobody can register it
	// later and inherit the links pointing at somebody else's old profile.
	// Nothing renders it — the profile route 404s and every API surface
	// substitutes (deleted_accounts.go).
	//
	// `role` goes back to member: an account nobody holds is not an instance
	// admin, and leaving it would let a tombstone satisfy the last-admin
	// check for the next person who tries to leave.
	//
	// `moved_to` goes with the rest of the identity columns (docs/adr/090).
	// It is a sentence about where to find this person, and somebody who
	// deleted their account asked for the opposite of that.
	if _, err := tx.Exec(`
		UPDATE users SET
			email = NULL,
			display_name = '',
			bio = '',
			avatar_url = '',
			links = '[]',
			contact_phone = '', contact_email = '', contact_note = '',
			role = 'member',
			trusted_contributor = 0,
			hide_amended_linings = 0,
			hide_ai_work = 0,
			credit_added_patches = 0,
			start_on_my_quilt = 0,
			feed_secret_hash = NULL,
			moved_to = NULL,
			public_key = NULL,
			private_key = NULL,
			deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'),
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = ?`, userID); err != nil {
		return fmt.Errorf("tombstone: %w", err)
	}

	return nil
}

// sendDeletionConfirmation writes to the address the account is losing, while
// it still has one.
//
// It goes out directly rather than through the notification channels: those
// resolve a recipient by user ID and are preference-gated, and neither works
// for an account that is about to stop existing. Without SMTP there is
// nothing to send and nothing to apologise for — an instance can run entirely
// on invite links and passkeys, and this is not the feature that changes it.
func sendDeletionConfirmation(db *database.DB, cfg *config.Config, displayName, username, email string) {
	if cfg == nil || !cfg.SMTP.Configured() || email == "" {
		return
	}

	instance := settings.EffectiveName(db, cfg)
	name := displayName
	if name == "" {
		name = username
	}

	body := fmt.Sprintf(
		"Hello %s,\n\n"+
			"Your account on %s has been deleted, at your own request, just now.\n\n"+
			"What is gone: your email address, display name, bio, links and contact card; "+
			"your passkeys, recovery codes, sessions and calendar link; your notification "+
			"settings; every patch membership you held; and the quilts you had connected "+
			"or followed.\n\n"+
			"What remains: the things you took part in — proposals, votes, comments, "+
			"notices, events and attestations — kept so the community's record stays whole. "+
			"They now show as \"%s\" with no link and no name.\n\n"+
			"Your username stays retired rather than freed, so nobody else can take it and "+
			"inherit links meant for you.\n\n"+
			"Two limits worth knowing. Anything that already federated to other servers is "+
			"held under their policies; %s sends a deletion notice but cannot enforce it. "+
			"And a data export taken before today is a copy nobody here can reach into.\n\n"+
			"If you did not do this, contact the stewards of %s: %s\n",
		name, instance, DeletedAccountName, instance, instance,
		weblink.Absolute(cfg.Instance.Domain, "/label"),
	)

	smtp := cfg.SMTP
	msg := fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nSubject: Your %s account has been deleted\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		mail.SanitizeHeader(smtp.From), mail.SanitizeHeader(email), mail.SanitizeHeader(instance), body,
	)
	// Off the request: SMTP is somebody else's server, and somebody deleting
	// their account should not be made to wait on it.
	go func(to string, msg []byte) {
		if err := mail.Send(smtp, []string{to}, msg); err != nil {
			log.Printf("account deletion: confirmation to %s failed: %v", to, err)
		}
	}(email, []byte(msg))
}

// eraseHelpOf carries out deletionRules for help requests: a person who
// volunteered stops, and a person who asked is erased.
//
// As a volunteer: every standing match they hold ends as the volunteer
// stepping back. The trigger on memberships already did this for every patch
// they were still in when the purge took their memberships; this covers a
// match the trigger could not reach, and the recipient waits for a new one.
//
// As a recipient: each request they asked from their own account loses its
// standing match (the recipient stepping back), is withdrawn if it was still
// being worked on, and is erased through helpErase, the rule the sweep runs.
// Their recipient rows are then emptied whether or not any request remains.
// A recipient a coordinator entered for somebody who phoned has no user_id
// and is not this person, so it is untouched.
func eraseHelpOf(tx *sql.Tx, userID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.Exec(
		`UPDATE help_matches SET ended_at = ?, ended_reason = 'volunteer'
		  WHERE volunteer_id = ? AND ended_at IS NULL`, now, userID); err != nil {
		return fmt.Errorf("end help matches: %w", err)
	}

	recipients, err := idsOf(tx, `SELECT id FROM help_recipients WHERE user_id = ?`, userID)
	if err != nil {
		return fmt.Errorf("help recipients: %w", err)
	}
	for recipientID := range recipients {
		if _, err := tx.Exec(
			`UPDATE help_matches SET ended_at = ?, ended_reason = 'recipient'
			  WHERE ended_at IS NULL
			    AND request_id IN (SELECT id FROM help_requests WHERE recipient_id = ?)`,
			now, recipientID); err != nil {
			return fmt.Errorf("end recipient's help matches: %w", err)
		}
		if _, err := tx.Exec(
			`UPDATE help_requests SET state = 'withdrawn', closed_at = ?, updated_at = ?
			  WHERE recipient_id = ?
			    AND state IN ('received', 'open', 'accepted', 'matched')`,
			now, now, recipientID); err != nil {
			return fmt.Errorf("withdraw recipient's help requests: %w", err)
		}
		requests, err := idsOf(tx,
			`SELECT id FROM help_requests WHERE recipient_id = ? AND erased_at IS NULL`, recipientID)
		if err != nil {
			return fmt.Errorf("recipient's help requests: %w", err)
		}
		for requestID := range requests {
			if err := helpErase(tx, requestID); err != nil {
				return err
			}
		}
		if err := helpEraseRecipient(tx, recipientID, now); err != nil {
			return err
		}
	}
	return nil
}
