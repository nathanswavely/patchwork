package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

func (s *seeder) seedNotifications() {
	notifs := s.profile.notifications

	for _, n := range notifs {
		id := auth.NewUUIDv7()
		userID := s.userIDs[n.userIdx]
		createdAt := s.ts(s.rng.Intn(30) + 1)

		var readAt *string
		if n.read {
			r := s.ts(s.rng.Intn(5))
			readAt = &r
		}

		_, err := s.db.Exec(`INSERT INTO notifications (id, user_id, type, title, body, link, read_at, created_at, node_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
			id, userID, n.nType, n.title, n.body, n.link, readAt, createdAt, notifications.NodeIDFromLink(s.db, n.link))
		if err != nil {
			log.Fatalf("seed notification: %v", err)
		}
		s.stats.notifications++
	}

	// admin@localhost (index 0) — seed a fixed inbox so the bell panel shows a
	// list + "View all" link, letting E2E assert it unconditionally. Added after
	// the rng-driven loop with FIXED timestamps (NOT s.ts()): consuming seeder
	// rng here would shift downstream draws (seedUnclaimedPatches' random
	// follower picks) and break the new-user zero-membership invariant.
	adminNotifs := []struct {
		nType, title, body, link string
		read                     bool
		// The patch's slug, for a row whose link does not lead into it.
		patch string
	}{
		// Linked at the global events list rather than at its patch's own
		// events page, which is where a real event.suggested points. The
		// badge test below needs a target that stays inside the social
		// shell: a workspace route remounts the bell, and the remount's
		// refresh would supply the right count whether or not reading
		// updated it.
		{string(notifications.EventSuggested), "Event suggested: First Friday Gallery Walk", "Someone suggested an event for the First Friday Collective.", "/events", false, "first-friday-collective"},
		{string(notifications.ProposalNew), "New proposal: Anti-harassment policy", "A new proposal has been created for the Lancaster Arts District.", "/patches/lancaster-arts-district/governance/proposals", false, ""},
		{string(notifications.MembershipJoined), "New member joined First Friday", "David Park has joined the First Friday Collective.", "/patches/first-friday-collective/members", true, ""},
	}
	// Two deep links to single entities, the shapes issue #56 got wrong: an
	// event (addressed globally) and a charter (needs its 'docs/' segment).
	// Both are unreachable by construction if the shapes regress, which is
	// what notifications.spec.js clicks — so they're seeded from real ids
	// rather than left to whichever notification happens to be first.
	if eventID, eventTitle, ok := s.firstEvent(); ok {
		adminNotifs = append(adminNotifs, struct {
			nType, title, body, link string
			read                     bool
			patch                    string
		}{string(notifications.EventSubmissionApproved), "Your event was approved: " + eventTitle, "It is on the calendar now.", weblink.Event(eventID), false, ""})
	}
	if slug, docID, docTitle, ok := s.firstGovernanceDoc(); ok {
		adminNotifs = append(adminNotifs, struct {
			nType, title, body, link string
			read                     bool
			patch                    string
		}{string(notifications.GovernanceDocUpdated), "Charter updated: " + docTitle, "The charter was amended.", weblink.GovernanceDoc(slug, docID), false, ""})
	}
	// Inserted oldest first, so the id order the list sorts by agrees with
	// the timestamps: the first entry is the newest.
	for i := len(adminNotifs) - 1; i >= 0; i-- {
		n := adminNotifs[i]
		createdAt := clock.Format(s.now.AddDate(0, 0, -(i + 1)))
		var readAt *string
		if n.read {
			r := clock.Format(s.now)
			readAt = &r
		}
		nodeID := notifications.NodeIDFromLink(s.db, n.link)
		if n.patch != "" {
			nodeID = notifications.NodeIDFromLink(s.db, "/patches/"+n.patch)
		}
		_, err := s.db.Exec(`INSERT INTO notifications (id, user_id, type, title, body, link, read_at, created_at, node_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
			auth.NewUUIDv7(), s.userIDs[0], n.nType, n.title, n.body, n.link, readAt, createdAt, nodeID)
		if err != nil {
			log.Fatalf("seed admin notification: %v", err)
		}
		s.stats.notifications++
	}
}

// firstEvent and firstGovernanceDoc read back one seeded row each, so a
// notification can deep-link to something that actually exists. Ordered by id
// (UUIDv7, time-sortable) rather than left to SQLite's row order, so the same
// seed produces the same fixture every run.
func (s *seeder) firstEvent() (id, title string, ok bool) {
	err := s.db.QueryRow(
		`SELECT id, title FROM events WHERE status = 'active' ORDER BY id LIMIT 1`,
	).Scan(&id, &title)
	return id, title, err == nil
}

func (s *seeder) firstGovernanceDoc() (slug, id, title string, ok bool) {
	err := s.db.QueryRow(
		`SELECT n.slug, g.id, g.title FROM governance_docs g
		 JOIN nodes n ON g.node_id = n.id ORDER BY g.id LIMIT 1`,
	).Scan(&slug, &id, &title)
	return slug, id, title, err == nil
}

// ---------------------------------------------------------------------------
// Audit Log
// ---------------------------------------------------------------------------

type auditDef struct {
	action     string
	entityType string
	desc       string
}

// The action column holds what LogAuditEvent writes — "node.create", not
// "create". These seeded rows carried the bare verb, so the admin audit log's
// Action filter, whose options are the real dotted actions, matched none of
// them and every filter read empty on a demo instance. The entity types were
// right all along; only the actions were not.
//
// Audit actions are string literals at their call sites rather than constants,
// so nothing here can be compile-checked the way the notification fixtures now
// are. TestSeededAuditActionsExist keeps them honest instead — which is why
// this is a package-level var rather than a slice inside the function.
var seededAuditActions = []auditDef{
	{"user.create", "user", "user_registered"},
	{"node.create", "node", "node_created"},
	{"node.create", "node", "node_created"},
	{"event.create", "event", "event_created"},
	{"event.create", "event", "event_created"},
	{"membership.join", "membership", "membership_joined"},
	{"membership.join", "membership", "membership_joined"},
	{"membership.approve", "membership", "membership_approved"},
	{"proposal.create", "proposal", "proposal_created"},
	{"proposal.resolved", "proposal", "proposal_approved"},
	{"governance.create", "governance_doc", "governance_doc_created"},
	{"report.create", "report", "report_submitted"},
	{"report.resolve", "report", "report_reviewed"},
}

func (s *seeder) seedAuditLog() {
	actions := seededAuditActions

	for _, a := range actions {
		id := auth.NewUUIDv7()
		userID := s.pick(s.userIDs)

		var entityID string
		switch a.entityType {
		case "node":
			entityID = s.pick(s.nodeIDs)
		default:
			entityID = auth.NewUUIDv7()
		}

		metadataBytes, err := json.Marshal(map[string]any{"action_detail": a.desc})
		if err != nil {
			metadataBytes = []byte("{}")
		}
		metadata := string(metadataBytes)
		createdAt := s.ts(s.rng.Intn(120) + 1)

		if _, err := s.db.Exec(`INSERT INTO audit_log (id, user_id, action, entity_type, entity_id, metadata, ip_address, created_at)
			VALUES (?, ?, ?, ?, ?, ?, '127.0.0.1', ?)`,
			id, userID, a.action, a.entityType, entityID, metadata, createdAt); err != nil {
			log.Fatalf("seed: insert audit entry: %v", err)
		}
	}
}

// ---------------------------------------------------------------------------
// Federation Data — simulated cross-instance AP followers
// ---------------------------------------------------------------------------

func (s *seeder) seedFederationData() {
	remoteInstances := []struct{ domain, userSlug string }{
		{"philly-music.example.com", "philly-dj"},
		{"nyc-arts.example.com", "brooklyn-painter"},
		{"dc-community.example.com", "dc-organizer"},
	}

	for i, remote := range remoteInstances {
		if i >= len(s.nodeIDs) {
			break
		}
		id := auth.NewUUIDv7()
		remoteActorID := fmt.Sprintf("https://%s/ap/users/%s", remote.domain, remote.userSlug)
		remoteInbox := fmt.Sprintf("https://%s/ap/users/%s/inbox", remote.domain, remote.userSlug)
		createdAt := s.ts(s.rng.Intn(30) + 10)
		_, err := s.db.Exec(`INSERT INTO ap_followers (id, local_actor_type, local_actor_id, remote_actor_id, remote_inbox, accepted, created_at) VALUES (?, 'node', ?, ?, ?, 1, ?)`,
			id, s.nodeIDs[i], remoteActorID, remoteInbox, createdAt)
		if err != nil {
			log.Printf("warning: seed ap follower: %v", err)
			continue
		}
		s.stats.apFollowers++
	}
}

func (s *seeder) seedUnclaimedPatches() {
	// Insert the system user for unclaimed patches.
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO users (id, username, display_name, role, bio, avatar_url, created_at, updated_at)
		VALUES ('00000000-0000-0000-0000-000000000000', '_system', 'Community', 'member', '', '', ?, ?)`,
		s.ts(365), s.ts(365)); err != nil {
		log.Fatalf("seed: insert system user: %v", err)
	}

	unclaimed := s.profile.unclaimed

	for _, u := range unclaimed {
		id := auth.NewUUIDv7()
		nodeSlug := slug(u.name)

		linksJSON := "[]"
		if len(u.links) > 0 {
			b, _ := json.Marshal(u.links)
			linksJSON = string(b)
		}

		// Appearance stays NULL, and for an unclaimed patch that is not just
		// the honest default (see appearanceFor) but the only truthful one:
		// nobody has claimed it, so nobody has chosen how its tile looks.
		apID := fmt.Sprintf("https://%s/ap/nodes/%s", "patchwork.local", id)
		createdAt := s.ts(s.rng.Intn(60) + 30)

		submissionSource := u.submissionSource
		if submissionSource == "" {
			submissionSource = "admin"
		}
		var submittedBy interface{}
		if u.submitterIdx != nil && *u.submitterIdx < len(s.userIDs) {
			submittedBy = s.userIDs[*u.submitterIdx]
		}

		// A listing's membership policy is inert until a claim activates it,
		// and setup asks the claimant for one (claims.go). Seeded closed so
		// the fixture matches what unclaimed.go writes.
		_, err := s.db.Exec(
			`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, website, links, visibility, membership_policy, appearance, status, submitted_by, submission_source, ap_id, created_at, updated_at, follower_permissions)
			 VALUES (?, '00000000-0000-0000-0000-000000000000', ?, ?, ?, ?, ?, ?, ?, ?, 'public', 'invite_only', ?, 'unclaimed', ?, ?, ?, ?, ?, '{}')`,
			id, u.name, nodeSlug, u.desc, u.lat, u.lng, u.address, u.website, linksJSON, nil, submittedBy, submissionSource, apID, createdAt, createdAt,
		)
		if err != nil {
			log.Printf("warning: seed unclaimed %s: %v", u.name, err)
			continue
		}

		// Assign tags.
		for _, tagName := range u.tags {
			var tagID string
			if s.db.QueryRow("SELECT id FROM tags WHERE name = ?", tagName).Scan(&tagID) == nil {
				if _, err := s.db.Exec("INSERT OR IGNORE INTO node_tags (node_id, tag_id) VALUES (?, ?)", id, tagID); err != nil {
					log.Fatalf("seed: tag unclaimed patch: %v", err)
				}
			}
		}

		// Add some followers from existing users to test affinity.
		followerCount := s.rng.Intn(5) + 2
		for j := 0; j < followerCount && j < len(s.userIDs); j++ {
			userIdx := s.rng.Intn(len(s.userIDs))
			memID := auth.NewUUIDv7()
			if _, err := s.db.Exec(
				`INSERT OR IGNORE INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, 'follower', 'active', ?)`,
				memID, s.userIDs[userIdx], id, s.ts(s.rng.Intn(30)+5),
			); err != nil {
				log.Fatalf("seed: insert follower: %v", err)
			}
		}

		s.stats.nodes++
	}

	// Also create pending_review submissions for admin queue testing.
	pendingSubmissions := s.profile.pendingSubmissions

	for _, u := range pendingSubmissions {
		id := auth.NewUUIDv7()
		nodeSlug := slug(u.name)
		createdAt := s.ts(s.rng.Intn(5) + 1)

		// Use a random existing user as submitter.
		submitterIdx := s.rng.Intn(len(s.userIDs))

		if _, err := s.db.Exec(
			`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, visibility, membership_policy, status, submitted_by, submission_source, created_at, updated_at, follower_permissions)
			 VALUES (?, '00000000-0000-0000-0000-000000000000', ?, ?, ?, ?, ?, '', 'public', 'invite_only', 'pending_review', ?, 'community', ?, ?, '{}')`,
			id, u.name, nodeSlug, u.desc, u.lat, u.lng, s.userIDs[submitterIdx], createdAt, createdAt,
		); err != nil {
			log.Fatalf("seed: insert pending patch: %v", err)
		}

		for _, tagName := range u.tags {
			var tagID string
			if s.db.QueryRow("SELECT id FROM tags WHERE name = ?", tagName).Scan(&tagID) == nil {
				if _, err := s.db.Exec("INSERT OR IGNORE INTO node_tags (node_id, tag_id) VALUES (?, ?)", id, tagID); err != nil {
					log.Fatalf("seed: tag pending patch: %v", err)
				}
			}
		}
	}

	log.Printf("  seeded %d unclaimed patches + %d pending submissions", len(unclaimed), len(pendingSubmissions))
}

// ---------------------------------------------------------------------------
// Extra Memberships — curated overlap a profile can't express through the
// generic random join pass (e.g. "every member of this band is an admin",
// or "these musicians specifically follow these venues"). No-op when a
// profile doesn't set profileData.extraMemberships (e.g. arts).
// ---------------------------------------------------------------------------

func (s *seeder) seedExtraMemberships() {
	if len(s.profile.extraMemberships) == 0 {
		return
	}

	slugToID := make(map[string]string)
	rows, _ := s.db.Query("SELECT id, slug FROM nodes")
	for rows.Next() {
		var id, slug string
		if err := rows.Scan(&id, &slug); err != nil {
			log.Fatalf("seed: scan node slug: %v", err)
		}
		slugToID[slug] = id
	}
	rows.Close()

	for _, em := range s.profile.extraMemberships {
		if em.userIdx >= len(s.userIDs) {
			continue
		}
		nodeID := slugToID[em.nodeSlug]
		if nodeID == "" {
			log.Printf("warning: extra membership node %s not found", em.nodeSlug)
			continue
		}
		userID := s.userIDs[em.userIdx]

		var existing string
		if err := s.db.QueryRow("SELECT id FROM memberships WHERE user_id = ? AND node_id = ?", userID, nodeID).Scan(&existing); err == nil {
			// Already joined via the random pass or another curated row — leave it.
			continue
		}

		id := auth.NewUUIDv7()
		_, err := s.db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, ?, 'active', ?)`,
			id, userID, nodeID, em.role, s.ts(s.rng.Intn(120)+10))
		if err != nil {
			log.Printf("warning: seed extra membership: %v", err)
			continue
		}
		s.nodeMembers[nodeID] = append(s.nodeMembers[nodeID], userID)
		s.stats.memberships++
	}
}

func slug(name string) string {
	s := strings.ToLower(name)
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		if r == ' ' || r == '-' {
			return '-'
		}
		return -1
	}, s)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return strings.Trim(s, "-")
}
