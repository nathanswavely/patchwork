package main

import (
	"log"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
)

func (s *seeder) seedMemberships() {
	// Node owners get admin membership.
	type ownerInfo struct {
		nodeID  string
		ownerID string
	}
	rows, err := s.db.Query("SELECT id, owner_id FROM nodes")
	if err != nil {
		log.Fatalf("query nodes for memberships: %v", err)
	}
	var owners []ownerInfo
	for rows.Next() {
		var o ownerInfo
		if err := rows.Scan(&o.nodeID, &o.ownerID); err != nil {
			log.Fatalf("seed: scan owner: %v", err)
		}
		owners = append(owners, o)
	}
	rows.Close()

	inserted := make(map[string]bool)

	for _, o := range owners {
		key := o.ownerID + ":" + o.nodeID
		if inserted[key] {
			continue
		}
		id := auth.NewUUIDv7()
		_, err := s.db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, 'admin', 'active', ?)`,
			id, o.ownerID, o.nodeID, s.ts(s.rng.Intn(30)+150))
		if err != nil {
			log.Fatalf("seed owner membership: %v", err)
		}
		inserted[key] = true
		s.nodeMembers[o.nodeID] = append(s.nodeMembers[o.nodeID], o.ownerID)
		s.stats.memberships++
	}

	policyMap := make(map[string]string)
	prows, _ := s.db.Query("SELECT id, membership_policy FROM nodes")
	for prows.Next() {
		var nid, pol string
		if err := prows.Scan(&nid, &pol); err != nil {
			log.Fatalf("seed: scan node policy: %v", err)
		}
		policyMap[nid] = pol
	}
	prows.Close()

	// Invite-only nodes (bands, per CLAUDE.md's governance shape — "invite-only,
	// all members are admins") don't take random self-joins. Their membership
	// is curated explicitly via profileData.extraMemberships instead, so 2-6
	// member bands stay plausible instead of ballooning from the random pool.
	var joinableNodeIDs []string
	for _, nodeID := range s.nodeIDs {
		if policyMap[nodeID] != "invite_only" {
			joinableNodeIDs = append(joinableNodeIDs, nodeID)
		}
	}

	// Each user joins 4-8 nodes (more overlap = richer inferred threads).
	roles := []string{"member", "member", "member", "admin", "follower", "follower"}

	for _, userID := range s.userIDs {
		numNodes := 4 + s.rng.Intn(5)
		perm := s.rng.Perm(len(joinableNodeIDs))
		for i := 0; i < numNodes && i < len(perm); i++ {
			nodeID := joinableNodeIDs[perm[i]]
			key := userID + ":" + nodeID
			if inserted[key] {
				continue
			}

			role := roles[s.rng.Intn(len(roles))]
			status := "active"
			if policyMap[nodeID] == "approval_required" && s.rng.Intn(5) == 0 {
				status = "pending"
			}

			id := auth.NewUUIDv7()
			_, err := s.db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, ?, ?, ?)`,
				id, userID, nodeID, role, status, s.ts(s.rng.Intn(120)+10))
			if err != nil {
				log.Fatalf("seed membership: %v", err)
			}
			inserted[key] = true
			if status == "active" {
				s.nodeMembers[nodeID] = append(s.nodeMembers[nodeID], userID)
			}
			s.stats.memberships++
		}
	}
}

// ---------------------------------------------------------------------------
// Dev Personas — specific test accounts with controlled membership patterns
// ---------------------------------------------------------------------------

func (s *seeder) seedDevPersonas() {
	type persona struct {
		email       string
		username    string
		displayName string
		bio         string
		role        string // site role
		// Membership pattern: "admin:3" means admin of 3 random nodes,
		// "member:5" means member of 5, "follower:8" means follower of 8
		adminOf    int
		memberOf   int
		followerOf int
	}

	personas := []persona{
		{
			email: "new@localhost", username: "new-user", displayName: "New User",
			bio:  "Just signed up. Haven't joined anything yet.",
			role: "member",
		},
		{
			email: "lurker@localhost", username: "lurker", displayName: "Quiet Observer",
			bio:        "I follow everything but never join.",
			role:       "member",
			followerOf: 12,
		},
		{
			email: "active@localhost", username: "active-member", displayName: "Active Member",
			bio:        "I'm involved in a bunch of stuff.",
			role:       "member",
			adminOf:    1,
			memberOf:   5,
			followerOf: 3,
		},
		{
			email: "organizer@localhost", username: "organizer", displayName: "Super Organizer",
			bio:        "I run half the patches in this town.",
			role:       "member",
			adminOf:    6,
			memberOf:   4,
			followerOf: 2,
		},
		{
			email: "admin@localhost", username: "patchwork-admin", displayName: "Patchwork Admin",
			bio:        "Platform administrator for the Lancaster Patchwork instance.",
			role:       "admin",
			adminOf:    3,
			memberOf:   5,
			followerOf: 4,
		},
	}

	// Dev personas join like any other self-serve user — they shouldn't land
	// on invite-only bands (self-join is blocked there; membership is
	// curated admin-only, per CLAUDE.md's band governance shape).
	policyMap := make(map[string]string)
	prows, _ := s.db.Query("SELECT id, membership_policy FROM nodes")
	for prows.Next() {
		var nid, pol string
		if err := prows.Scan(&nid, &pol); err != nil {
			log.Fatalf("seed: scan node policy: %v", err)
		}
		policyMap[nid] = pol
	}
	prows.Close()
	var joinableNodeIDs []string
	for _, nodeID := range s.nodeIDs {
		if policyMap[nodeID] != "invite_only" {
			joinableNodeIDs = append(joinableNodeIDs, nodeID)
		}
	}

	// admin@localhost already exists from seedUsers — skip creating, just set memberships
	for _, p := range personas {
		var userID string
		err := s.db.QueryRow("SELECT id FROM users WHERE email = ?", p.email).Scan(&userID)

		if err != nil {
			// User doesn't exist — create
			userID = auth.NewUUIDv7()
			createdAt := s.ts(30)
			personaAPID := ap.UserAPID(ap.GetDomain(), userID)
			_, err := s.db.Exec(`INSERT INTO users (id, email, username, display_name, bio, role, created_at, updated_at, ap_id)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				userID, p.email, p.username, p.displayName, p.bio, p.role, createdAt, createdAt, personaAPID)
			if err != nil {
				log.Printf("skip persona %s: %v", p.username, err)
				continue
			}
			s.userIDs = append(s.userIDs, userID)
			s.stats.users++
		}

		// Clear existing memberships for this persona (so re-seed is clean)
		if _, err := s.db.Exec("DELETE FROM memberships WHERE user_id = ?", userID); err != nil {
			log.Fatalf("seed: clear memberships: %v", err)
		}

		// Assign memberships
		perm := s.rng.Perm(len(joinableNodeIDs))
		idx := 0

		assign := func(count int, role string) {
			for i := 0; i < count && idx < len(perm); i++ {
				nodeID := joinableNodeIDs[perm[idx]]
				idx++
				id := auth.NewUUIDv7()
				if _, err := s.db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, ?, 'active', ?)`,
					id, userID, nodeID, role, s.ts(s.rng.Intn(60)+5)); err != nil {
					log.Fatalf("seed: insert membership: %v", err)
				}
				s.stats.memberships++
			}
		}

		assign(p.adminOf, "admin")
		assign(p.memberOf, "member")
		assign(p.followerOf, "follower")

		// Guarantee the dev admin is an admin of code-and-coffee so E2E tests
		// can deterministically reach its patch-admin settings page, and a
		// member of lancaster-arts-district — the governance, proposal-voting,
		// and double-join specs all assert member-only UI/behavior there as
		// the admin. Before this guarantee that membership fell out of rng
		// luck and broke whenever the dataset changed shape.
		//
		// Fixed timestamps (NOT s.ts()): this block runs before
		// seedProposals, so consuming seeder rng would shift every
		// downstream draw and break specs that pin vote tallies. These
		// memberships also never enter s.nodeMembers, so the admin is never
		// a seeded voter — proposal-voting.spec.js owns the admin's votes.
		if p.email == "admin@localhost" {
			guarantees := []struct{ slug, role string }{
				{"code-and-coffee", "admin"},
				{"lancaster-arts-district", "member"},
			}
			for _, g := range guarantees {
				var nodeID string
				if err := s.db.QueryRow("SELECT id FROM nodes WHERE slug = ?", g.slug).Scan(&nodeID); err != nil {
					continue
				}
				if _, err := s.db.Exec("DELETE FROM memberships WHERE user_id = ? AND node_id = ?", userID, nodeID); err != nil {
					log.Fatalf("seed: clear persona membership: %v", err)
				}
				joinedAt := clock.Format(s.now.AddDate(0, 0, -45))
				if _, err := s.db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, ?, 'active', ?)`,
					auth.NewUUIDv7(), userID, nodeID, g.role, joinedAt); err != nil {
					log.Fatalf("seed: insert persona membership: %v", err)
				}
				s.stats.memberships++
			}
		}
	}
}

// seedJoinFlowPersona creates the account that join-follow.spec.js owns for
// join/leave/follow round trips. Unlike the rng-assigned personas above, its
// memberships are deterministic: exactly one membership in a quiet patch (so
// the zero-membership /welcome redirect never fires) and guaranteed
// non-membership in lancaster-writers-guild, the patch that spec joins and
// leaves. No other spec may assert on this user or on writers-guild membership.
func (s *seeder) seedJoinFlowPersona() {
	// Plain timestamps, NOT s.ts(): that would consume rng draws and shift
	// every random decision after this point (vote tallies, memberships, …)
	// that other specs pin their assertions to.
	userID := auth.NewUUIDv7()
	createdAt := clock.Format(s.now.AddDate(0, 0, -30))
	joinedAt := clock.Format(s.now.AddDate(0, 0, -20))
	apID := ap.UserAPID(ap.GetDomain(), userID)
	_, err := s.db.Exec(`INSERT INTO users (id, email, username, display_name, bio, role, created_at, updated_at, ap_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		userID, "joiner@localhost", "joiner", "Join Flow Tester",
		"E2E account for membership round trips.", "member", createdAt, createdAt, apID)
	if err != nil {
		log.Printf("skip joiner persona: %v", err)
		return
	}
	s.stats.users++

	var homeNodeID string
	if err := s.db.QueryRow("SELECT id FROM nodes WHERE slug = 'yoga-in-the-park'").Scan(&homeNodeID); err != nil {
		log.Printf("warning: joiner home patch: %v", err)
		return
	}
	if _, err := s.db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, 'member', 'active', ?)`,
		auth.NewUUIDv7(), userID, homeNodeID, joinedAt); err != nil {
		log.Fatalf("seed: insert joiner membership: %v", err)
	}
	s.stats.memberships++
}

// ---------------------------------------------------------------------------
// Events — 40+ events spanning past, present, and future
// ---------------------------------------------------------------------------

type eventDef struct {
	title       string
	description string
	nodeSlug    string
	location    string
	daysOffset  int
	durationH   int
	// The event's own page out on the web (docs/adr/079), empty where a
	// real organizer would not have one. A drop-in wrench night has no
	// ticket page; a six-week ceramics course does. Both states are worth
	// seeding — the field is optional, and a demo instance where every
	// event has a link teaches the wrong thing about it.
	eventURL string
}
