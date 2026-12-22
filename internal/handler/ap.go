package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// acceptsActivityPub returns true if the Accept header indicates an AP client.
func acceptsActivityPub(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "application/activity+json") ||
		strings.Contains(accept, "application/ld+json")
}

// writeAP encodes v as JSON with the AP content type.
func writeAP(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/activity+json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("ap: encode response: %v", err)
	}
}

// publicKeyObject builds the publicKey sub-object for an AP actor.
func publicKeyObject(actorID, publicKeyPEM string) map[string]string {
	return map[string]string{
		"id":           actorID + "#main-key",
		"owner":        actorID,
		"publicKeyPem": publicKeyPEM,
	}
}

// APUser serves GET /ap/users/{id}.
// Returns a Person actor with publicKey, inbox, outbox, followers, following.
func APUser(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := r.PathValue("id")
		if userID == "" {
			http.Error(w, `{"error":"user id required"}`, http.StatusBadRequest)
			return
		}

		// A deleted account answers 410 rather than 404 (docs/adr/086). The
		// fediverse reads Gone as "this actor existed and is finished", which
		// is what stops remote servers retrying and is the same statement the
		// Delete activity made on the way out. 404 would read as a transient
		// miss and leave the cached copy in place.
		if accountDeleted(db, userID) {
			http.Error(w, `{"error":"account deleted"}`, http.StatusGone)
			return
		}

		if !acceptsActivityPub(r) {
			domain := ap.GetDomain()
			// Redirect to web UI.
			var username string
			err := db.QueryRow("SELECT username FROM users WHERE id = ? AND suspended_at IS NULL", userID).Scan(&username)
			if err != nil {
				http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
				return
			}
			http.Redirect(w, r, fmt.Sprintf("https://%s/users/%s", domain, username), http.StatusSeeOther)
			return
		}

		var u model.User
		var publicKey sql.NullString
		err := db.QueryRow(
			`SELECT id, username, display_name, bio, avatar_url, role, COALESCE(moved_to,''), created_at, updated_at, public_key
			 FROM users WHERE id = ? AND suspended_at IS NULL`, userID,
		).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Bio, &u.AvatarURL, &u.Role, &u.MovedTo, &u.CreatedAt, &u.UpdatedAt, &publicKey)
		if err != nil {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()
		actor := ap.UserToActor(u, domain)

		// Build response map to include publicKey.
		resp := map[string]interface{}{
			"@context":          actor.Context,
			"type":              actor.Type,
			"id":                actor.ID,
			"name":              actor.Name,
			"preferredUsername": actor.PreferredUsername,
			"summary":           actor.Summary,
			"url":               actor.URL,
			"inbox":             actor.Inbox,
			"outbox":            actor.Outbox,
			"followers":         actor.Followers,
			"following":         actor.Following,
		}
		if publicKey.Valid && publicKey.String != "" {
			resp["publicKey"] = publicKeyObject(actor.ID, publicKey.String)
		}
		// The moved-to pointer, and the context term that gives it meaning
		// (docs/adr/090). Both only when there is a pointer: an actor that
		// has not moved keeps exactly the document it had.
		if actor.MovedTo != "" {
			resp["movedTo"] = actor.MovedTo
			resp["@context"] = ap.MovedToContext()
		}

		writeAP(w, resp)
	}
}

// APNode serves GET /ap/nodes/{id}.
// Returns an Organization actor with publicKey, inbox, outbox, followers.
//
// Federation is public-only (docs/adr/024): a private patch has no actor
// document at all — resolving one would make private patches discoverable and
// followable from the fediverse. A patch that flips public→private therefore
// reads as deleted from outside, which is exactly the indistinguishability
// docs/adr/024 promises; its ap_followers rows survive the flip, so flipping
// back to public resumes federation with the same followers.
func APNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeID := r.PathValue("id")
		if nodeID == "" {
			http.Error(w, `{"error":"node id required"}`, http.StatusBadRequest)
			return
		}

		if !acceptsActivityPub(r) {
			domain := ap.GetDomain()
			var slug string
			err := db.QueryRow("SELECT slug FROM nodes WHERE id = ? AND status IN ('active','unclaimed') AND removed_at IS NULL AND visibility = 'public'", nodeID).Scan(&slug)
			if err != nil {
				http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
				return
			}
			http.Redirect(w, r, fmt.Sprintf("https://%s/patches/%s", domain, slug), http.StatusSeeOther)
			return
		}

		var n model.Node
		var publicKey sql.NullString
		err := db.QueryRow(
			`SELECT id, owner_id, name, slug, description, latitude, longitude, address, website, visibility, membership_policy, COALESCE(moved_to,''), created_at, updated_at, public_key
			 FROM nodes WHERE id = ? AND status IN ('active','unclaimed') AND removed_at IS NULL AND visibility = 'public'`, nodeID,
		).Scan(&n.ID, &n.OwnerID, &n.Name, &n.Slug, &n.Description, &n.Latitude, &n.Longitude, &n.Address, &n.Website, &n.Visibility, &n.MembershipPolicy, &n.MovedTo, &n.CreatedAt, &n.UpdatedAt, &publicKey)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()
		actor := ap.NodeToActor(n, domain)

		resp := map[string]interface{}{
			"@context":          actor.Context,
			"type":              actor.Type,
			"id":                actor.ID,
			"name":              actor.Name,
			"preferredUsername": actor.PreferredUsername,
			"summary":           actor.Summary,
			"url":               actor.URL,
			"inbox":             actor.Inbox,
			"outbox":            actor.Outbox,
			"followers":         actor.Followers,
			"following":         actor.Following,
		}
		if publicKey.Valid && publicKey.String != "" {
			resp["publicKey"] = publicKeyObject(actor.ID, publicKey.String)
		}
		// The moved-to pointer, and the context term that gives it meaning
		// (docs/adr/090). Both only when there is a pointer: an actor that
		// has not moved keeps exactly the document it had.
		if actor.MovedTo != "" {
			resp["movedTo"] = actor.MovedTo
			resp["@context"] = ap.MovedToContext()
		}

		writeAP(w, resp)
	}
}

// APEvent serves GET /ap/events/{id}.
// Returns an Event object.
func APEvent(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		eventID := r.PathValue("id")
		if eventID == "" {
			http.Error(w, `{"error":"event id required"}`, http.StatusBadRequest)
			return
		}

		if !acceptsActivityPub(r) {
			domain := ap.GetDomain()
			http.Redirect(w, r, fmt.Sprintf("https://%s/events/%s", domain, eventID), http.StatusSeeOther)
			return
		}

		// Federation is public-only (docs/adr/024): only a public event on a
		// live public patch has an addressable AP object. broadcastEventCreate
		// applies the same visibility rule on the way out.
		var e model.Event
		err := db.QueryRow(
			`SELECT e.id, e.node_id, e.created_by, e.title, e.description, e.location, e.latitude, e.longitude, e.starts_at, e.ends_at, e.recurrence, e.visibility, e.ai_use, e.image_ai, e.created_at, e.updated_at
			 FROM events e JOIN nodes n ON n.id = e.node_id
			 WHERE e.id = ? AND e.removed_at IS NULL AND e.status = 'active' AND e.visibility = 'public'
			   AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL AND n.visibility = 'public'`, eventID,
		).Scan(&e.ID, &e.NodeID, &e.CreatedBy, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Recurrence, &e.Visibility, &e.AIUse, &e.ImageAI, &e.CreatedAt, &e.UpdatedAt)
		if err != nil {
			http.Error(w, `{"error":"event not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()
		obj := ap.EventToObject(e, domain)

		writeAP(w, obj)
	}
}

// APProposal serves GET /ap/proposals/{id}.
// Returns a gv:Proposal object.
func APProposal(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proposalID := r.PathValue("id")
		if proposalID == "" {
			http.Error(w, `{"error":"proposal id required"}`, http.StatusBadRequest)
			return
		}

		if !acceptsActivityPub(r) {
			domain := ap.GetDomain()
			http.Redirect(w, r, fmt.Sprintf("https://%s/proposals/%s", domain, proposalID), http.StatusSeeOther)
			return
		}

		var p model.Proposal
		var apID sql.NullString
		err := db.QueryRow(
			`SELECT p.id, p.node_id, p.author_id, p.title, p.body, p.status, p.proposal_type, p.duration_hours, p.voting_ends_at, p.created_at, p.updated_at, p.ap_id, p.ai_use
			 FROM proposals p
			 JOIN nodes n ON n.id = p.node_id
			 WHERE p.id = ?
			   AND n.visibility = 'public' AND n.status IN ('active','unclaimed')
			   AND n.removed_at IS NULL AND n.public_governance_record = 'everyone'`, proposalID,
		).Scan(&p.ID, &p.NodeID, &p.AuthorID, &p.Title, &p.Body, &p.Status, &p.ProposalType, &p.DurationHours, &p.VotingEndsAt, &p.CreatedAt, &p.UpdatedAt, &apID, &p.AIUse)
		if err != nil {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}
		// The pull side asks what the push side asks: whether this proposal
		// may leave the instance at all. A closed record never may
		// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md),
		// and neither may a removal, whatever the record's setting
		// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
		if !proposalFederates(db, p.NodeID, p.ID) {
			http.Error(w, `{"error":"proposal not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()
		proposalAPID := ap.ProposalAPID(domain, p.ID)
		if apID.Valid && apID.String != "" {
			proposalAPID = apID.String
		}

		resp := map[string]interface{}{
			"@context": []interface{}{
				"https://www.w3.org/ns/activitystreams",
				map[string]string{"gv": "https://" + domain + "/ns/governance#"},
			},
			"type":          "gv:Proposal",
			"id":            proposalAPID,
			"name":          p.Title,
			"content":       p.Body,
			"context":       ap.NodeAPID(domain, p.NodeID),
			"status":        p.Status,
			"proposalType":  p.ProposalType,
			"durationHours": p.DurationHours,
			"published":     p.CreatedAt,
			"updated":       p.UpdatedAt,
		}
		if p.VotingEndsAt != nil {
			resp["votingEndsAt"] = *p.VotingEndsAt
		}
		// The push side of this object gates its attribution (docs/adr/006);
		// the pull side is the same object served to an anonymous fetch, so it
		// asks the same question. Only a member can author a proposal here, so
		// naming one publishes a membership that may be switched out of sight.
		if !membershipHidden(db, p.NodeID, p.AuthorID) {
			resp["attributedTo"] = ap.UserAPID(domain, p.AuthorID)
		}

		writeAP(w, resp)
	}
}

// APGovernanceDoc serves GET /ap/governance/{id}.
// Returns a gv:GovernanceDocument object.
func APGovernanceDoc(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		docID := r.PathValue("id")
		if docID == "" {
			http.Error(w, `{"error":"governance doc id required"}`, http.StatusBadRequest)
			return
		}

		if !acceptsActivityPub(r) {
			domain := ap.GetDomain()
			http.Redirect(w, r, fmt.Sprintf("https://%s/governance/%s", domain, docID), http.StatusSeeOther)
			return
		}

		// Only public docs federate: the fediverse has no session to check a
		// membership against, so members-only is off the wire entirely
		// (docs/adr/036).
		var doc model.GovernanceDoc
		err := db.QueryRow(
			`SELECT g.id, g.node_id, g.title, g.body, g.version, g.created_by, g.created_at, g.updated_at
			 FROM governance_docs g
			 JOIN nodes n ON n.id = g.node_id
			 WHERE g.id = ? AND g.visibility = 'public'
			   AND n.visibility = 'public' AND n.status IN ('active','unclaimed')
			   AND n.removed_at IS NULL`, docID,
		).Scan(&doc.ID, &doc.NodeID, &doc.Title, &doc.Body, &doc.Version, &doc.CreatedBy, &doc.CreatedAt, &doc.UpdatedAt)
		if err != nil {
			http.Error(w, `{"error":"governance doc not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()

		resp := map[string]interface{}{
			"@context": []interface{}{
				"https://www.w3.org/ns/activitystreams",
				map[string]string{"gv": "https://" + domain + "/ns/governance#"},
			},
			"type":      "gv:GovernanceDocument",
			"id":        fmt.Sprintf("https://%s/ap/governance/%s", domain, doc.ID),
			"name":      doc.Title,
			"content":   doc.Body,
			"version":   doc.Version,
			"context":   ap.NodeAPID(domain, doc.NodeID),
			"published": doc.CreatedAt,
			"updated":   doc.UpdatedAt,
		}
		// As above: editing a charter takes a membership, so the editor is
		// named only where that membership is not hidden (docs/adr/006).
		if !membershipHidden(db, doc.NodeID, doc.CreatedBy) {
			resp["attributedTo"] = ap.UserAPID(domain, doc.CreatedBy)
		}

		writeAP(w, resp)
	}
}

// APNodeOutbox serves GET /ap/nodes/{id}/outbox.
// Returns an OrderedCollection of recent activities for this node.
func APNodeOutbox(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeID := r.PathValue("id")
		if nodeID == "" {
			http.Error(w, `{"error":"node id required"}`, http.StatusBadRequest)
			return
		}

		// Verify node exists and federates: the outbox is a fully public
		// surface, so a private patch doesn't serve one (docs/adr/024).
		var exists int
		if err := db.QueryRow("SELECT 1 FROM nodes WHERE id = ? AND status IN ('active','unclaimed') AND removed_at IS NULL AND visibility = 'public'", nodeID).Scan(&exists); err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()
		baseURL := fmt.Sprintf("https://%s", domain)
		outboxID := fmt.Sprintf("%s/ap/nodes/%s/outbox", baseURL, nodeID)

		// Collect recent public events as Create activities — non-public
		// events never federate (broadcastEventCreate applies the same rule).
		rows, err := db.Query(
			`SELECT id, title, description, location, latitude, longitude, starts_at, ends_at, recurrence, visibility, ai_use, image_ai, created_at, updated_at
			 FROM events WHERE node_id = ? AND removed_at IS NULL AND status = 'active' AND visibility = 'public' ORDER BY created_at DESC LIMIT 50`, nodeID,
		)
		if err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var items []interface{}
		for rows.Next() {
			var e model.Event
			if err := rows.Scan(&e.ID, &e.Title, &e.Description, &e.Location, &e.Latitude, &e.Longitude, &e.StartsAt, &e.EndsAt, &e.Recurrence, &e.Visibility, &e.AIUse, &e.ImageAI, &e.CreatedAt, &e.UpdatedAt); err != nil {
				continue
			}
			e.NodeID = nodeID
			obj := ap.EventToObject(e, domain)
			activity := ap.Activity{
				Context: ap.Context,
				Type:    "Create",
				ID:      fmt.Sprintf("%s/ap/nodes/%s/outbox/create-event-%s", baseURL, nodeID, e.ID),
				Actor:   fmt.Sprintf("%s/ap/nodes/%s", baseURL, nodeID),
				Object:  obj,
			}
			items = append(items, activity)
		}

		collection := ap.OrderedCollection{
			Context:      ap.Context,
			Type:         "OrderedCollection",
			ID:           outboxID,
			TotalItems:   len(items),
			OrderedItems: items,
		}

		writeAP(w, collection)
	}
}

// APNodeFollowers serves GET /ap/nodes/{id}/followers.
// Returns a Collection of followers.
func APNodeFollowers(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeID := r.PathValue("id")
		if nodeID == "" {
			http.Error(w, `{"error":"node id required"}`, http.StatusBadRequest)
			return
		}

		// Verify node exists and federates: like the outbox, the followers
		// collection is a fully public surface, so a private patch doesn't
		// serve one (docs/adr/024).
		var exists int
		if err := db.QueryRow("SELECT 1 FROM nodes WHERE id = ? AND status IN ('active','unclaimed') AND removed_at IS NULL AND visibility = 'public'", nodeID).Scan(&exists); err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()
		baseURL := fmt.Sprintf("https://%s", domain)
		followersID := fmt.Sprintf("%s/ap/nodes/%s/followers", baseURL, nodeID)

		// Count active, non-suspended, non-deleted local followers. Local
		// follower identities are strictly private and never enumerated in
		// Items — only the aggregate count contributes to TotalItems.
		var localCount int
		if err := db.QueryRow(
			`SELECT COUNT(*) FROM memberships m
			 JOIN users u ON u.id = m.user_id
			 WHERE m.node_id = ? AND m.role = 'follower' AND m.status = 'active'
			   AND u.suspended_at IS NULL AND u.deleted_at IS NULL`, nodeID,
		).Scan(&localCount); err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Count remote AP followers.
		var remoteCount int
		if err := db.QueryRow("SELECT COUNT(*) FROM ap_followers WHERE local_actor_type = 'node' AND local_actor_id = ? AND accepted = 1", nodeID).Scan(&remoteCount); err != nil {
			log.Printf("ap: count node %s remote followers: %v", nodeID, err)
		}

		// Collect public remote follower actor IDs only.
		var items []interface{}
		rows, err := db.Query("SELECT remote_actor_id FROM ap_followers WHERE local_actor_type = 'node' AND local_actor_id = ? AND accepted = 1", nodeID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var actorID string
				if rows.Scan(&actorID) == nil {
					items = append(items, actorID)
				}
			}
		}

		collection := ap.Collection{
			Context:    ap.Context,
			Type:       "Collection",
			ID:         followersID,
			TotalItems: localCount + remoteCount,
			Items:      items,
		}

		writeAP(w, collection)
	}
}

// APUserOutbox serves GET /ap/users/{id}/outbox.
// Returns an OrderedCollection (currently empty, placeholder for future federation).
func APUserOutbox(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := r.PathValue("id")
		if userID == "" {
			http.Error(w, `{"error":"user id required"}`, http.StatusBadRequest)
			return
		}

		// Verify user exists.
		var exists int
		if err := db.QueryRow("SELECT 1 FROM users WHERE id = ? AND suspended_at IS NULL AND deleted_at IS NULL", userID).Scan(&exists); err != nil {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()
		outboxID := fmt.Sprintf("https://%s/ap/users/%s/outbox", domain, userID)

		collection := ap.OrderedCollection{
			Context:      ap.Context,
			Type:         "OrderedCollection",
			ID:           outboxID,
			TotalItems:   0,
			OrderedItems: []interface{}{},
		}

		writeAP(w, collection)
	}
}

// APUserFollowers serves GET /ap/users/{id}/followers.
// Returns a Collection of followers (currently minimal).
func APUserFollowers(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := r.PathValue("id")
		if userID == "" {
			http.Error(w, `{"error":"user id required"}`, http.StatusBadRequest)
			return
		}

		// Verify user exists.
		var exists int
		if err := db.QueryRow("SELECT 1 FROM users WHERE id = ? AND suspended_at IS NULL AND deleted_at IS NULL", userID).Scan(&exists); err != nil {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}

		domain := ap.GetDomain()
		followersID := fmt.Sprintf("https://%s/ap/users/%s/followers", domain, userID)

		// Count remote AP followers.
		var remoteCount int
		if err := db.QueryRow("SELECT COUNT(*) FROM ap_followers WHERE local_actor_type = 'user' AND local_actor_id = ? AND accepted = 1", userID).Scan(&remoteCount); err != nil {
			log.Printf("ap: count user %s remote followers: %v", userID, err)
		}

		var items []interface{}
		rows, err := db.Query("SELECT remote_actor_id FROM ap_followers WHERE local_actor_type = 'user' AND local_actor_id = ? AND accepted = 1", userID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var actorID string
				if rows.Scan(&actorID) == nil {
					items = append(items, actorID)
				}
			}
		}

		collection := ap.Collection{
			Context:    ap.Context,
			Type:       "Collection",
			ID:         followersID,
			TotalItems: remoteCount,
			Items:      items,
		}

		writeAP(w, collection)
	}
}

// proposalForBroadcast is the proposal as it may leave the instance. An
// amendment to a members-only charter carries that charter's proposed text,
// which the public record withholds from anyone outside the room
// (docs/adr/036), so the federated copy drops it the same way.
func proposalForBroadcast(db *database.DB, nodeID string, p model.Proposal) model.Proposal {
	if p.TargetDoc == "" {
		return p
	}
	// A read that fails withholds the text, the way a members-only doc would.
	if hidden, err := membersOnlyDocFilenames(db, nodeID); err != nil || hidden[p.TargetDoc] {
		p.ProposedBody = ""
	}
	return p
}
