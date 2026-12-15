package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// NodeLiningStatuses returns node_id → lining status (pristine/stale/diverged)
// for every lining row. Nodes without a lining row are absent; treat absent as
// pristine. For an active node that's still transient (AutoUpdateLinings
// creates the missing row at startup); for an unclaimed patch it's permanent
// and legitimate — unclaimed patches carry no lining at all (docs/adr/039),
// so absence there is outside lining semantics, never a divergence to filter
// on.
func NodeLiningStatuses(db *database.DB) map[string]string {
	rows, err := db.Query("SELECT node_id, body FROM governance_docs WHERE kind = 'lining'")
	if err != nil {
		return map[string]string{}
	}
	defer rows.Close()
	statuses := map[string]string{}
	for rows.Next() {
		var nodeID, body string
		if rows.Scan(&nodeID, &body) != nil {
			continue
		}
		statuses[nodeID] = governance.LiningStatus(body)
	}
	return statuses
}

// hideAmendedLinings reports whether this request's discovery surfaces should
// omit amended-lining patches (docs/adr/037). Strictest wins: quilt policy
// (instance setting) hides for everyone including signed-out visitors; the
// per-user switch can hide when policy shows, never the reverse.
func hideAmendedLinings(db *database.DB, r *http.Request) bool {
	if quiltHidesAmendedLinings(db) {
		return true
	}
	if user := middleware.UserFromContext(r.Context()); user != nil {
		var hide int
		if err := db.QueryRow("SELECT hide_amended_linings FROM users WHERE id = ?", user.ID).Scan(&hide); err != nil {
			log.Printf("lining_update: lookup hide_amended_linings for %s: %v", user.ID, err)
		}
		return hide == 1
	}
	return false
}

// quiltHidesAmendedLinings is the quilt-policy half of hideAmendedLinings,
// for a surface with no viewer to ask about, such as a subscribed feed.
func quiltHidesAmendedLinings(db *database.DB) bool {
	v, ok := settings.Get(db, settings.KeyHideAmendedLinings)
	return ok && v == "true"
}

// GetInstanceLining handles GET /api/v1/instance/lining — the current shipped
// lining text. Public: its most important reader is deciding whether to
// create a patch, and adoption should never be a surprise (docs/adr/037).
func GetInstanceLining(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"title":   DefaultLiningTitle,
			"body":    governance.CurrentLiningBody(),
			"version": governance.CurrentLiningVersion(),
		}); err != nil {
			log.Printf("lining_update: encode instance lining: %v", err)
		}
	}
}

// AutoUpdateLinings brings every active patch's lining to the current shipped
// text (docs/adr/037). Runs at startup, after the governance repo backfill.
// Scoped to active patches only — unclaimed patches carry no governance at
// all (docs/adr/039), so they are never a source of missing or stale rows.
// Two passes:
//
//  1. Patches with no lining row at all (nodes created before the lining
//     existed, or inserted by paths that bypass CreateNode) get one, pristine.
//  2. Stale linings — bodies matching an older shipped version or a legacy
//     pre-lineage draft — are rewritten to the current text, with a version
//     bump, a git mirror commit, and a notification to the patch's members.
//     Notified, never asked: a pristine patch agreed to the baseline,
//     whatever it currently says.
//
// Diverged linings (bodies matching no shipped version) are never touched —
// that patch amended its lining and owns the divergence.
//
// Returns (created, updated).
func AutoUpdateLinings(db *database.DB) (int, int, error) {
	rows, err := db.Query(
		`SELECT n.id, n.owner_id, n.slug, n.name FROM nodes n
		 WHERE n.status = 'active' AND n.removed_at IS NULL
		   AND NOT EXISTS (SELECT 1 FROM governance_docs g WHERE g.node_id = n.id AND g.kind = 'lining')`)
	if err != nil {
		return 0, 0, fmt.Errorf("list nodes missing linings: %w", err)
	}
	type nodeRef struct{ id, ownerID, slug, name string }
	var missing []nodeRef
	for rows.Next() {
		var n nodeRef
		if err := rows.Scan(&n.id, &n.ownerID, &n.slug, &n.name); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("scan node: %w", err)
		}
		missing = append(missing, n)
	}
	rows.Close()

	created := 0
	for _, n := range missing {
		CreateDefaultLining(db, n.id, n.ownerID)
		created++
	}

	rows, err = db.Query(
		`SELECT g.id, g.node_id, g.body, g.version, n.slug, n.name FROM governance_docs g
		 JOIN nodes n ON n.id = g.node_id AND n.status = 'active' AND n.removed_at IS NULL
		 WHERE g.kind = 'lining'`)
	if err != nil {
		return created, 0, fmt.Errorf("list linings: %w", err)
	}
	type staleRef struct {
		docID, nodeID, nodeSlug, nodeName string
		version                           int
	}
	var stale []staleRef
	for rows.Next() {
		var docID, nodeID, body, slug, name string
		var version int
		if err := rows.Scan(&docID, &nodeID, &body, &version, &slug, &name); err != nil {
			rows.Close()
			return created, 0, fmt.Errorf("scan lining: %w", err)
		}
		if governance.LiningStatus(body) == governance.LiningStale {
			stale = append(stale, staleRef{docID, nodeID, slug, name, version})
		}
	}
	rows.Close()

	current := governance.CurrentLiningBody()
	commitMsg := "The lining, v" + strconv.Itoa(governance.CurrentLiningVersion()) + " (shipped with Patchwork)"
	updated := 0
	var healed []notifications.Event
	for _, s := range stale {
		_, err := db.Exec(
			`UPDATE governance_docs SET body = ?, visibility = 'public', version = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			current, s.version+1, s.docID,
		)
		if err != nil {
			return created, updated, fmt.Errorf("update lining %s: %w", s.docID, err)
		}
		updated++

		// Mirror to git, best effort like every other DB→git write.
		if dataDir := governance.GetDataDir(); dataDir != "" {
			if _, gitErr := governance.DirectEdit(dataDir, s.nodeID,
				governanceFilename(DefaultLiningTitle), current,
				"Patchwork", "patchwork@"+s.nodeSlug+".local", commitMsg); gitErr != nil {
				log.Printf("lining: git mirror for node %s: %v", s.nodeID, gitErr)
			}
		}

		// No audit entry: audit_log.user_id references users, and this is a
		// system action with no user. The git commit and the notification are
		// the record.
		healed = append(healed, notifications.Event{
			Type:     notifications.LiningUpdated,
			NodeID:   s.nodeID,
			NodeSlug: s.nodeSlug,
			NodeName: s.nodeName,
			EntityID: s.docID,
			Title:    "The lining was updated",
			Link:     weblink.GovernanceDoc(s.nodeSlug, s.docID),
		})
	}

	notifyLiningUpdates(healed)

	return created, updated, nil
}

// notifyLiningUpdates delivers one rollout's per-patch lining-update events
// with at most one notification per user: a member of several healed patches
// hears once, with the count, instead of once per patch. Synchronous — this
// runs once at startup and nothing waits on it.
func notifyLiningUpdates(events []notifications.Event) {
	if pkgNotifier == nil || len(events) == 0 {
		return
	}
	pkgNotifier.NotifyCoalesced(events, func(userEvents []notifications.Event) notifications.Event {
		if len(userEvents) == 1 {
			return userEvents[0]
		}
		names := make([]string, len(userEvents))
		for i, e := range userEvents {
			names[i] = e.NodeName
		}
		return notifications.Event{
			Type:  notifications.LiningUpdated,
			Title: fmt.Sprintf("The lining was updated across %d of your patches", len(userEvents)),
			Body:  strings.Join(names, ", "),
		}
	})
}

// syncLiningToDB mirrors a merged amendment's file back into the
// governance_docs table — the canonical store for linings (docs/adr/011).
// Git keeps history and diffs; the DB row is what the governance hub,
// seamrip, and every other read path serve, so a merged amendment that
// stays only in git is invisible to the community that just voted it in.
// This is the symmetric inverse of UpdateGovernanceDoc's DB→git mirror: it
// reads the merged file from git HEAD (the merge is truth, not the
// proposal's proposed_body). It cannot undo the merge that preceded it, so a
// failure is returned rather than acted on — the apply paths record it as a
// divergence between git and the database instead of dropping it.
//
// Rules files have their own sync (governance.SyncRulesToDB); only
// markdown docs come through here.
func syncLiningToDB(db *database.DB, nodeID, targetDoc, proposedTitle, editorID string) error {
	if targetDoc == "" || !strings.HasSuffix(targetDoc, ".md") {
		return nil
	}
	dataDir := governance.GetDataDir()
	if dataDir == "" {
		return nil
	}
	content, err := governance.GetDocument(dataDir, nodeID, targetDoc)
	if err != nil {
		log.Printf("governance: DB sync of %s for node %s: read merged file: %v", targetDoc, nodeID, err)
		return err
	}

	// Find the row this file mirrors, using the same identity rule as the
	// DB→git direction: filename = governanceFilename(title).
	rows, err := db.Query("SELECT id, title, version FROM governance_docs WHERE node_id = ?", nodeID)
	if err != nil {
		return err
	}
	var docID string
	var version int
	for rows.Next() {
		var id, title string
		var v int
		if rows.Scan(&id, &title, &v) != nil {
			continue
		}
		if governanceFilename(title) == targetDoc {
			docID, version = id, v
			break
		}
	}
	_ = rows.Close()

	if docID != "" {
		// Body only — the title stays, because the title IS the filename
		// identity linking this row to targetDoc; renaming here would orphan
		// the git file for every future mirror write.
		_, err := db.Exec(
			`UPDATE governance_docs SET body = ?, version = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			content, version+1, docID,
		)
		return err
	}

	// No row yet — a doc that until now lived only in git (pre-ADR-011
	// forks, template docs). Create it so the canonical store has it.
	title := proposedTitle
	if title == "" {
		title = titleFromGovernanceFilename(targetDoc)
	}
	_, err = db.Exec(
		`INSERT INTO governance_docs (id, node_id, title, body, created_by) VALUES (?, ?, ?, ?, ?)`,
		auth.NewUUIDv7(), nodeID, title, content, editorID,
	)
	return err
}
