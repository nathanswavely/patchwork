package main

import (
	"database/sql"
	"fmt"
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
)

func (s *seeder) seedEvents() {
	events := s.profile.events

	type nodeGeo struct {
		id  string
		lat float64
		lng float64
	}
	slugToGeo := make(map[string]nodeGeo)
	rows, _ := s.db.Query("SELECT id, slug, latitude, longitude FROM nodes")
	for rows.Next() {
		var g nodeGeo
		var slug string
		var lat, lng sql.NullFloat64
		if err := rows.Scan(&g.id, &slug, &lat, &lng); err != nil {
			log.Fatalf("seed: scan node geo: %v", err)
		}
		if lat.Valid {
			g.lat = lat.Float64
		}
		if lng.Valid {
			g.lng = lng.Float64
		}
		slugToGeo[slug] = g
	}
	rows.Close()

	for _, e := range events {
		geo := slugToGeo[e.nodeSlug]
		if geo.id == "" {
			log.Printf("warning: event node %s not found", e.nodeSlug)
			continue
		}

		members := s.nodeMembers[geo.id]
		if len(members) == 0 {
			members = s.userIDs[:1]
		}
		creatorID := members[s.rng.Intn(len(members))]

		id := auth.NewUUIDv7()
		var startsAt, endsAt string
		if e.daysOffset < 0 {
			startsAt = s.ts(-e.daysOffset)
		} else {
			startsAt = s.futureTS(e.daysOffset)
		}
		st, _ := clock.Parse(startsAt)
		et := st.Add(time.Duration(e.durationH) * time.Hour)
		endsAt = clock.Format(et)

		lat := geo.lat + (s.rng.Float64()-0.5)*0.001
		lng := geo.lng + (s.rng.Float64()-0.5)*0.001

		createdAt := s.ts(-e.daysOffset + 14)
		apID := ap.EventAPID(ap.GetDomain(), id)

		_, err := s.db.Exec(`INSERT INTO events (id, node_id, created_by, title, description, location, latitude, longitude, starts_at, ends_at, event_url, visibility, created_at, updated_at, ap_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'public', ?, ?, ?)`,
			id, geo.id, creatorID, e.title, e.description, e.location, lat, lng, startsAt, endsAt, e.eventURL, createdAt, createdAt, apID)
		if err != nil {
			log.Fatalf("seed event %s: %v", e.title, err)
		}
		s.stats.events++
	}
}

// ---------------------------------------------------------------------------
// Proposals
// ---------------------------------------------------------------------------

type proposalDef struct {
	title        string
	body         string
	nodeSlug     string
	status       string
	proposalType string
	daysAgo      int
	durationH    int
}

func (s *seeder) seedProposals() {
	proposals := s.profile.proposals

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

	for _, p := range proposals {
		nodeID := slugToID[p.nodeSlug]
		if nodeID == "" {
			log.Printf("warning: proposal node %s not found", p.nodeSlug)
			continue
		}

		members := s.nodeMembers[nodeID]
		if len(members) == 0 {
			continue
		}
		authorID := members[s.rng.Intn(len(members))]

		id := auth.NewUUIDv7()
		createdAt := s.ts(p.daysAgo)
		apID := ap.ProposalAPID(ap.GetDomain(), id)

		var votingEndsAt *string
		if p.status == "open" {
			v := s.futureTS(p.durationH/24 - p.daysAgo)
			votingEndsAt = &v
		} else if p.status != "withdrawn" {
			v := s.ts(p.daysAgo - p.durationH/24)
			votingEndsAt = &v
		}

		// For amendment proposals, set up target doc and proposed branch
		var targetDoc, proposedBranch, proposedBody *string
		if p.proposalType == "amendment" {
			td := "community-standards.md"
			targetDoc = &td
			branchName := fmt.Sprintf("amendment-%s", id[:8])
			proposedBranch = &branchName
			pb := p.body
			proposedBody = &pb
		}

		_, err := s.db.Exec(`INSERT INTO proposals (id, node_id, author_id, title, body, status, proposal_type, duration_hours, voting_ends_at, created_at, updated_at, ap_id, target_doc, proposed_branch, proposed_body)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, nodeID, authorID, p.title, p.body, p.status, p.proposalType, p.durationH, votingEndsAt, createdAt, createdAt, apID, targetDoc, proposedBranch, proposedBody)
		if err != nil {
			log.Fatalf("seed proposal %s: %v", p.title, err)
		}

		// Create git branch for amendment proposals
		if targetDoc != nil && proposedBranch != nil && proposedBody != nil {
			_, branchErr := governance.CreateBranch(s.dataDir, nodeID, *proposedBranch, *targetDoc, *proposedBody, "Patchwork Seed", "seed@patchwork.local", "Proposed: "+p.title)
			if branchErr != nil {
				log.Printf("warning: create amendment branch for %s: %v", p.title, branchErr)
			}
		}

		numVotes := 3 + s.rng.Intn(6)
		if numVotes > len(members) {
			numVotes = len(members)
		}
		voterPerm := s.rng.Perm(len(members))
		for v := 0; v < numVotes; v++ {
			voterID := members[voterPerm[v]]
			voteID := auth.NewUUIDv7()

			var value string
			switch p.status {
			case "approved":
				if s.rng.Intn(5) == 0 {
					value = "reject"
				} else {
					value = "approve"
				}
			case "rejected":
				if s.rng.Intn(5) == 0 {
					value = "approve"
				} else {
					value = "reject"
				}
			default:
				values := []string{"approve", "approve", "reject", "abstain"}
				value = values[s.rng.Intn(len(values))]
			}

			voteAt := s.ts(p.daysAgo - s.rng.Intn(3))
			if _, err := s.db.Exec(`INSERT INTO votes (id, proposal_id, user_id, value, created_at) VALUES (?, ?, ?, ?, ?)`,
				voteID, id, voterID, value, voteAt); err != nil {
				log.Fatalf("seed: insert vote: %v", err)
			}
		}

		s.stats.proposals++
		switch p.status {
		case "open":
			s.stats.openProposals++
		case "approved":
			s.stats.approvedProposals++
		case "rejected":
			s.stats.rejectedProposals++
		case "withdrawn":
			s.stats.withdrawnProposals++
		}
	}
}

// ---------------------------------------------------------------------------
// Comments & Reactions — threaded discussion on proposals
// ---------------------------------------------------------------------------

func (s *seeder) seedComments() {
	// Gather proposals with their node members for realistic authorship
	type proposalInfo struct {
		id      string
		nodeID  string
		title   string
		status  string
		daysAgo int
	}

	rows, err := s.db.Query(`SELECT p.id, p.node_id, p.title, p.status,
		CAST(julianday('now') - julianday(p.created_at) AS INTEGER)
		FROM proposals p ORDER BY p.created_at DESC`)
	if err != nil {
		log.Printf("warning: query proposals for comments: %v", err)
		return
	}
	var proposals []proposalInfo
	for rows.Next() {
		var p proposalInfo
		if err := rows.Scan(&p.id, &p.nodeID, &p.title, &p.status, &p.daysAgo); err != nil {
			log.Fatalf("seed: scan proposal: %v", err)
		}
		proposals = append(proposals, p)
	}
	rows.Close()

	if len(proposals) == 0 {
		return
	}

	// Comment threads per proposal — keyed by proposal title substring for matching
	type commentDef struct {
		body    string
		emoji   string // reaction to add (empty = none)
		replies []struct {
			body  string
			emoji string
		}
	}

	// Generic governance comments that work for any proposal
	genericThreads := [][]commentDef{
		{
			{body: "I support this — it addresses something we've been talking about for months.", emoji: "👍"},
			{body: "Could we add a trial period so we can evaluate after 3 months?", emoji: "🤔", replies: []struct {
				body  string
				emoji string
			}{
				{body: "Good idea. A 90-day review clause would make this easier to approve.", emoji: "👍"},
			}},
			{body: "Has anyone looked at how other patches handle this? Would be good to learn from their experience.", emoji: ""},
		},
		{
			{body: "This is a great step forward. Count me in as a volunteer if it passes.", emoji: "👍"},
			{body: "I have concerns about the budget implications. Can we get a cost breakdown?", emoji: "🤔", replies: []struct {
				body  string
				emoji string
			}{
				{body: "I can put together numbers by next week. The initial estimate was in the proposal body.", emoji: ""},
				{body: "Thanks — that would help a lot. Hard to vote without knowing the full picture.", emoji: "👍"},
			}},
		},
		{
			{body: "The language in the proposal is clear and well-thought-out. Nice work.", emoji: "👍"},
			{body: "I think we should also consider accessibility. Not everyone can participate in the same way.", emoji: "🤔"},
			{body: "Fully support this. Let's move forward.", emoji: "👍"},
		},
		{
			{body: "This feels premature. Can we table it until we have more member input?", emoji: "🤔", replies: []struct {
				body  string
				emoji string
			}{
				{body: "We've discussed this at three meetings already. I think we have enough input.", emoji: ""},
			}},
			{body: "I'm a yes on this. The status quo isn't working.", emoji: "👍"},
		},
		{
			{body: "Love the intent but the enforcement section feels vague. Can we define specific consequences?", emoji: "🤔", replies: []struct {
				body  string
				emoji string
			}{
				{body: "Agreed — maybe a tiered system: warning, suspension, removal?", emoji: "👍"},
			}},
			{body: "Overdue change. The clearer our guidelines, the safer our spaces.", emoji: "👍"},
			{body: "Could we also address online behavior? Our Discord has had some issues.", emoji: "", replies: []struct {
				body  string
				emoji string
			}{
				{body: "Good point. Maybe that's a separate amendment though?", emoji: "🤔"},
			}},
		},
		{
			{body: "Strong yes from me. This aligns with our values.", emoji: "👍"},
			{body: "What's the timeline for implementation if this passes?", emoji: "🤔", replies: []struct {
				body  string
				emoji string
			}{
				{body: "I'd suggest 30 days from approval to give everyone time to adjust.", emoji: ""},
			}},
		},
		{
			{body: "I appreciate the author putting this together. It's a lot of work to draft a proposal.", emoji: "👍"},
			{body: "Minor suggestion: can we add a review date so this doesn't just sit forever?", emoji: ""},
		},
		{
			{body: "Not sure this is the right approach but I'm open to being convinced.", emoji: "🤔", replies: []struct {
				body  string
				emoji string
			}{
				{body: "What alternative would you prefer? Happy to discuss.", emoji: ""},
				{body: "I had similar reservations but the more I think about it, the more it makes sense.", emoji: "👍"},
			}},
		},
	}

	// Seed comments on first 8 proposals (or fewer if we have fewer)
	numToSeed := 8
	if numToSeed > len(proposals) {
		numToSeed = len(proposals)
	}

	for i := 0; i < numToSeed; i++ {
		p := proposals[i]
		threads := genericThreads[i%len(genericThreads)]

		members := s.nodeMembers[p.nodeID]
		if len(members) < 2 {
			continue
		}

		memberIdx := 0
		pickMember := func() string {
			uid := members[memberIdx%len(members)]
			memberIdx++
			return uid
		}

		for _, thread := range threads {
			commentID := auth.NewUUIDv7()
			authorID := pickMember()
			commentAge := p.daysAgo - 1 - s.rng.Intn(3)
			if commentAge < 0 {
				commentAge = 0
			}
			createdAt := s.ts(commentAge)

			_, err := s.db.Exec(`INSERT INTO proposal_comments (id, proposal_id, parent_id, author_id, body, created_at, updated_at)
				VALUES (?, ?, NULL, ?, ?, ?, ?)`,
				commentID, p.id, authorID, thread.body, createdAt, createdAt)
			if err != nil {
				log.Printf("warning: seed comment: %v", err)
				continue
			}
			s.stats.comments++

			// Add reaction to this comment
			if thread.emoji != "" {
				reactorID := pickMember()
				reactionID := auth.NewUUIDv7()
				_, err := s.db.Exec(`INSERT INTO comment_reactions (id, comment_id, user_id, emoji, created_at)
					VALUES (?, ?, ?, ?, ?)`,
					reactionID, commentID, reactorID, thread.emoji, createdAt)
				if err != nil {
					log.Printf("warning: seed reaction: %v", err)
				} else {
					s.stats.reactions++
				}
			}

			// Add replies
			for _, reply := range thread.replies {
				replyID := auth.NewUUIDv7()
				replyAuthor := pickMember()
				replyAge := commentAge - 1
				if replyAge < 0 {
					replyAge = 0
				}
				replyAt := s.ts(replyAge)

				_, err := s.db.Exec(`INSERT INTO proposal_comments (id, proposal_id, parent_id, author_id, body, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?)`,
					replyID, p.id, commentID, replyAuthor, reply.body, replyAt, replyAt)
				if err != nil {
					log.Printf("warning: seed reply: %v", err)
					continue
				}
				s.stats.comments++

				if reply.emoji != "" {
					reactorID := pickMember()
					reactionID := auth.NewUUIDv7()
					_, err := s.db.Exec(`INSERT INTO comment_reactions (id, comment_id, user_id, emoji, created_at)
						VALUES (?, ?, ?, ?, ?)`,
						reactionID, replyID, reactorID, reply.emoji, replyAt)
					if err != nil {
						log.Printf("warning: seed reply reaction: %v", err)
					} else {
						s.stats.reactions++
					}
				}
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Revisions — versioned edits showing proposal evolution
// ---------------------------------------------------------------------------

func (s *seeder) seedRevisions() {
	// Pick 3 proposals that have been around long enough to have revisions
	type proposalInfo struct {
		id       string
		nodeID   string
		title    string
		body     string
		authorID string
	}

	rows, err := s.db.Query(`SELECT p.id, p.node_id, p.title, p.body, p.author_id
		FROM proposals p
		WHERE p.status IN ('approved', 'open')
		ORDER BY p.created_at ASC LIMIT 3`)
	if err != nil {
		log.Printf("warning: query proposals for revisions: %v", err)
		return
	}
	var proposals []proposalInfo
	for rows.Next() {
		var p proposalInfo
		if err := rows.Scan(&p.id, &p.nodeID, &p.title, &p.body, &p.authorID); err != nil {
			log.Fatalf("seed: scan proposal: %v", err)
		}
		proposals = append(proposals, p)
	}
	rows.Close()

	type revisionDef struct {
		titleSuffix string
		bodySuffix  string
		changeNote  string
	}

	// Revision patterns — each proposal gets 1-2 revisions
	revisionSets := [][]revisionDef{
		{
			{titleSuffix: "", bodySuffix: " (Draft: initial wording before community feedback.)", changeNote: "Initial draft submitted for discussion"},
			{titleSuffix: "", bodySuffix: "", changeNote: "Updated quorum value based on community feedback"},
		},
		{
			{titleSuffix: "", bodySuffix: " Preliminary version without cost estimates.", changeNote: "Added cost breakdown and timeline after member request"},
		},
		{
			{titleSuffix: " (v1)", bodySuffix: " Original scope was broader.", changeNote: "Narrowed scope to focus on immediate needs"},
			{titleSuffix: "", bodySuffix: "", changeNote: "Incorporated accessibility suggestions from discussion"},
		},
	}

	for i, p := range proposals {
		revisions := revisionSets[i%len(revisionSets)]

		for j, rev := range revisions {
			revID := auth.NewUUIDv7()
			revNum := j + 1
			revTitle := p.title + rev.titleSuffix
			revBody := p.body + rev.bodySuffix
			createdAt := s.ts(30 - j*3) // revisions spaced a few days apart

			_, err := s.db.Exec(`INSERT INTO proposal_revisions (id, proposal_id, title, body, proposed_body, revision_number, author_id, change_note, created_at)
				VALUES (?, ?, ?, ?, NULL, ?, ?, ?, ?)`,
				revID, p.id, revTitle, revBody, revNum, p.authorID, rev.changeNote, createdAt)
			if err != nil {
				log.Printf("warning: seed revision: %v", err)
				continue
			}
			s.stats.revisions++
		}
	}
}

// ---------------------------------------------------------------------------
// Governance Docs
// ---------------------------------------------------------------------------

func (s *seeder) seedGovernanceDocs() {
	docs := s.profile.govDocs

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

	for _, d := range docs {
		nodeID := slugToID[d.nodeSlug]
		if nodeID == "" {
			continue
		}

		members := s.nodeMembers[nodeID]
		if len(members) == 0 {
			continue
		}
		creatorID := members[0]

		id := auth.NewUUIDv7()
		createdAt := s.ts(s.rng.Intn(60) + 60)
		// Seeded charters are published: demo data exists to be read by a
		// signed-out visitor, which is the opposite of the members-only
		// default a real new doc gets (docs/adr/036). The seeder runs after
		// migrations, so migration 037's title backfill can't reach these
		// rows — kind is set here (docs/adr/037).
		kind := "charter"
		if d.title == governance.DefaultLiningTitle {
			kind = "lining"
		}
		_, err := s.db.Exec(`INSERT INTO governance_docs (id, node_id, title, body, kind, visibility, version, created_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 'public', 1, ?, ?, ?)`,
			id, nodeID, d.title, d.body, kind, creatorID, createdAt, createdAt)
		if err != nil {
			log.Fatalf("seed governance doc %s: %v", d.title, err)
		}

		// Also write the governance doc to the node's git repo
		filename := slug(d.title) + ".md"
		_, gitErr := governance.DirectEdit(s.dataDir, nodeID, filename, d.body, "Patchwork Admin", "admin@patchwork.local", "Initial governance doc: "+d.title)
		if gitErr != nil {
			log.Printf("warning: governance git write for %s/%s: %v", d.nodeSlug, d.title, gitErr)
		}

		s.stats.govDocs++
	}
}

// ---------------------------------------------------------------------------
// Content Reports
// ---------------------------------------------------------------------------

func (s *seeder) seedReports() {
	type reportDef struct {
		entityType     string
		reason         string
		details        string
		status         string
		resolutionNote string
	}

	reports := []reportDef{
		{"event", "spam", "This event appears to be promoting a commercial product rather than a community activity.", "pending", ""},
		{"node", "inappropriate", "Description contains language that may be unwelcoming to certain community members.", "pending", ""},
		{"event", "misinformation", "Event location is incorrect. This venue closed last month.", "dismissed", "Reporter confirmed venue reopened under new management."},
		{"event", "harassment", "Event organizer made unwelcoming comments to attendees at the last session.", "resolved", "Organizer has been contacted and agreed to community guidelines refresher."},
	}

	var eventIDs []string
	erows, _ := s.db.Query("SELECT id FROM events LIMIT 10")
	for erows.Next() {
		var id string
		if err := erows.Scan(&id); err != nil {
			log.Fatalf("seed: scan event: %v", err)
		}
		eventIDs = append(eventIDs, id)
	}
	erows.Close()

	adminID := s.userIDs[0]

	for i, r := range reports {
		id := auth.NewUUIDv7()
		reporterID := s.userIDs[s.rng.Intn(len(s.userIDs))]

		var entityID string
		if r.entityType == "event" && len(eventIDs) > 0 {
			entityID = eventIDs[i%len(eventIDs)]
		} else {
			entityID = s.nodeIDs[s.rng.Intn(len(s.nodeIDs))]
		}

		var reviewedBy *string
		if r.status != "pending" {
			reviewedBy = &adminID
		}

		createdAt := s.ts(s.rng.Intn(20) + 5)
		_, err := s.db.Exec(`INSERT INTO content_reports (id, reporter_id, entity_type, entity_id, reason, details, status, reviewed_by, resolution_note, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, reporterID, r.entityType, entityID, r.reason, r.details, r.status, reviewedBy, r.resolutionNote, createdAt, createdAt)
		if err != nil {
			log.Fatalf("seed report: %v", err)
		}
		s.stats.reports++
	}
}

// ---------------------------------------------------------------------------
// Notifications
// ---------------------------------------------------------------------------
