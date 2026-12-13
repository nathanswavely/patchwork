package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"time"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// options are the seeder's flags, parsed by parseOptions so a test can ask
// what a bare invocation means without running one.
type options struct {
	dbPath string
	force  bool
	// devSessions writes devSessionTokens. Off unless asked for: the tokens
	// are constants in this file and printed in the README, so on any seeded
	// instance a stranger can reach, a session written by default is
	// instance admin for the price of one cookie. `make seed`, `make
	// seed-force` and the e2e global setup ask for them; a hosted example
	// quilt never does.
	devSessions bool
}

func parseOptions(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	fs.StringVar(&o.dbPath, "db", "data/patchwork.db", "path to SQLite database")
	fs.BoolVar(&o.force, "force", false, "wipe existing seed data and re-seed")
	fs.BoolVar(&o.devSessions, "dev-sessions", false,
		"also write the role-ladder dev sessions (dev-admin-token and the rest). Their tokens are public: local development and e2e only")
	err := fs.Parse(args)
	return o, err
}

// devSessionTokens are the role-ladder sessions the e2e suite and local
// development sign in with. The tokens are published, which is why
// writing them is opt-in (see options.devSessions).
var devSessionTokens = []struct{ email, token string }{
	{"admin@localhost", "dev-admin-token"},
	{"organizer@localhost", "dev-organizer-token"},
	{"active@localhost", "dev-active-token"},
	{"lurker@localhost", "dev-lurker-token"},
	{"new@localhost", "dev-new-token"},
	{"joiner@localhost", "dev-joiner-token"},
}

func main() {
	opts, err := parseOptions(os.Args[1:])
	if err != nil {
		os.Exit(2)
	}
	dbPath, force := &opts.dbPath, &opts.force

	profile := artsProfile()

	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		log.Fatalf("migrations fs: %v", err)
	}

	db, err := database.Open(*dbPath, migrations)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Printf("warning: closing database: %v", err)
		}
	}()

	// Set up AP domain and governance data dir
	ap.SetDomain("localhost")
	dataDir := filepath.Dir(*dbPath)
	governance.SetDataDir(dataDir)

	// Initialize instance governance repo
	if err := governance.InitInstanceRepo(dataDir); err != nil {
		log.Printf("warning: governance init: %v", err)
	}

	var count int
	err = db.QueryRow("SELECT COUNT(*) FROM users WHERE email = 'admin@localhost'").Scan(&count)
	if err != nil {
		log.Fatalf("check existing: %v", err)
	}

	// The seed is for empty dev databases only (docs/adr/009 — it must never
	// bootstrap a real instance). A database with users but no seed marker
	// (admin@localhost) holds real data: refuse, even with -force. The
	// system sentinel user (created by migration 015) doesn't count.
	var totalUsers int
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE id != '00000000-0000-0000-0000-000000000000'").Scan(&totalUsers); err != nil {
		log.Fatalf("check existing: %v", err)
	}
	if totalUsers > 0 && count == 0 {
		log.Fatalf("refusing to seed: %s contains %d users and no seed marker (admin@localhost). The seed is demo fiction for empty dev databases, never for a live instance (docs/adr/009).", *dbPath, totalUsers)
	}

	if count > 0 && !*force {
		fmt.Println("Seed data already exists. Use -force to wipe and re-seed.")
		return
	}

	if *force {
		log.Println("Wiping existing data...")
		wipe(db, dataDir)
	}

	log.Println("Seeding database...")
	s := newSeeder(db, dataDir, profile)
	s.run()

	// The Label says the quilt is a fixture (docs/adr/009, docs/adr/023).
	if err := seedLabel(db); err != nil {
		log.Fatalf("seed label: %v", err)
	}

	if opts.devSessions {
		writeDevSessions(db)
	}

	fmt.Printf(`
Seed complete:
  Users:         %d
  Nodes:         %d
  Events:        %d
  Memberships:   %d
  Proposals:     %d (%d open, %d approved, %d rejected, %d withdrawn)
  Comments:      %d
  Reactions:     %d
  Revisions:     %d
  Gov Docs:      %d
  Reports:       %d
  Notifications: %d
  AP Followers:  %d
  Gov Configs:   set on all %d nodes
`,
		s.stats.users,
		s.stats.nodes,
		s.stats.events,
		s.stats.memberships,
		s.stats.proposals, s.stats.openProposals, s.stats.approvedProposals, s.stats.rejectedProposals, s.stats.withdrawnProposals,
		s.stats.comments,
		s.stats.reactions,
		s.stats.revisions,
		s.stats.govDocs,
		s.stats.reports,
		s.stats.notifications,
		s.stats.apFollowers,
		s.stats.nodes,
	)
	if opts.devSessions {
		fmt.Print(`
  Dev sessions written. Their tokens are public: never serve this database
  where anyone else can reach it. Dev admin session token: dev-admin-token
  To use in browser console:
    document.cookie = "patchwork_session=dev-admin-token; path=/; max-age=31536000"
`)
	} else {
		fmt.Print(`
  No dev sessions written. Pass -dev-sessions (make seed does) to sign in
  with the dev-*-token cookies on a local instance.
`)
	}
}

// writeDevSessions creates a year-long session for each devSessionTokens
// user so the e2e suite and local development can act as any rung of the
// contributor ladder. Only the token's hash is stored, as for any session;
// the cookie value is the fixed token.
func writeDevSessions(db *database.DB) {
	expiresAt := clock.Format(time.Now().Add(365 * 24 * time.Hour))
	for _, u := range devSessionTokens {
		var userID string
		if err := db.QueryRow("SELECT id FROM users WHERE email = ?", u.email).Scan(&userID); err != nil {
			log.Printf("warning: could not find %s for dev session: %v", u.email, err)
			continue
		}
		tokenHash := auth.HashToken(u.token)
		if _, err := db.Exec("DELETE FROM sessions WHERE token = ?", tokenHash); err != nil {
			log.Printf("warning: could not clear dev session for %s: %v", u.email, err)
		}
		if _, err := db.Exec(
			"INSERT INTO sessions (id, user_id, token, expires_at, ip_address) VALUES (?, ?, ?, ?, ?)",
			auth.NewUUIDv7(), userID, tokenHash, expiresAt, "127.0.0.1",
		); err != nil {
			log.Printf("warning: could not create dev session for %s: %v", u.email, err)
		}
	}
}

func wipe(db *database.DB, dataDir string) {
	tables := []string{
		"claim_requests",
		"ap_followers", "ap_outbox_queue",
		"comment_reactions", "proposal_comments", "proposal_revisions", "proposal_outcomes",
		"notifications", "votes", "sense_answers", "content_reports", "audit_log",
		"governance_docs", "proposals", "events", "memberships",
		"node_tags", "tags", "nodes",
		"label_stewards", "label_cost_items", "label",
		"sessions", "credentials", "magic_links", "invite_links",
		"users",
	}
	for _, t := range tables {
		if _, err := db.Exec("DELETE FROM " + t); err != nil {
			log.Printf("warning: wipe %s: %v", t, err)
		}
	}

	// Clean governance repos
	if err := os.RemoveAll(filepath.Join(dataDir, "governance")); err != nil {
		log.Printf("warning: clean governance repos: %v", err)
	}
}

type stats struct {
	users, nodes                                int
	events, memberships                         int
	proposals, openProposals, approvedProposals int
	rejectedProposals, withdrawnProposals       int
	comments, reactions, revisions              int
	govDocs, reports, notifications             int
	apFollowers                                 int
}

type seeder struct {
	db      *database.DB
	dataDir string
	stats   stats
	rng     *rand.Rand
	now     time.Time
	profile profileData

	userIDs []string
	// nodeID -> slug mapping
	nodeIDs   []string
	nodeSlugs map[string]string
	// nodeID -> list of member userIDs (active)
	nodeMembers map[string][]string
}

func newSeeder(db *database.DB, dataDir string, profile profileData) *seeder {
	return &seeder{
		db:          db,
		dataDir:     dataDir,
		rng:         rand.New(rand.NewSource(42)),
		now:         time.Now().UTC(),
		profile:     profile,
		nodeSlugs:   make(map[string]string),
		nodeMembers: make(map[string][]string),
	}
}

func (s *seeder) run() {
	s.seedUsers()
	s.seedTags()
	s.seedNodes()
	s.seedMemberships()
	s.seedDevPersonas()
	s.seedJoinFlowPersona()
	s.seedUnclaimedPatches()
	s.seedExtraMemberships()
	s.seedEvents()
	s.seedProposals()
	s.seedComments()
	s.seedRevisions()
	s.seedGovernanceDocs()
	s.seedReports()
	s.seedNotifications()
	s.seedAuditLog()
	s.seedFederationData()
}

func (s *seeder) ts(daysAgo int) string {
	t := s.now.AddDate(0, 0, -daysAgo)
	h := s.rng.Intn(14) + 8
	m := s.rng.Intn(60)
	t = time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, time.UTC)
	return clock.Format(t)
}

func (s *seeder) futureTS(daysFromNow int) string {
	t := s.now.AddDate(0, 0, daysFromNow)
	h := s.rng.Intn(10) + 10
	m := s.rng.Intn(60)
	t = time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, time.UTC)
	return clock.Format(t)
}

func (s *seeder) pick(items []string) string {
	return items[s.rng.Intn(len(items))]
}

// ---------------------------------------------------------------------------
// Seed profiles — pluggable data tables. The seeding machinery below (all
// the seedXxx methods) is profile-agnostic; only these data tables differ
// between "arts" (default) and "music". Dev tokens (dev-admin-token etc.)
// are written by writeDevSessions, only under -dev-sessions, from fixed
// emails, and are identical across profiles.
// ---------------------------------------------------------------------------

// profileData holds every hand-authored data table a profile contributes.
// Generic/mechanical seed steps (dev personas, comment threads, revision
// notes, audit log, federation followers) stay shared and are not part of
// this struct.
type profileData struct {
	users              []userDef
	tags               []string
	nodes              []nodeDef
	events             []eventDef
	proposals          []proposalDef
	govDocs            []govDocDef
	notifications      []notifDef
	unclaimed          []unclaimedDef
	pendingSubmissions []unclaimedDef
	// extraMemberships wires curated membership overlap that the generic
	// random join pass can't express — e.g. invite-only bands where every
	// member must be an admin, or specific musicians following specific
	// venues so the affinity threads tell a coherent story.
	extraMemberships []extraMembershipDef
}

// extraMembershipDef assigns a specific user (by index into profileData.users)
// a specific role on a specific node (by slug), inserted after the generic
// random membership pass and after unclaimed patches exist.
type extraMembershipDef struct {
	userIdx  int
	nodeSlug string
	role     string // "admin", "member", or "follower"
}

type govDocDef struct {
	nodeSlug string
	title    string
	body     string
}

type notifDef struct {
	userIdx int
	nType   string
	title   string
	body    string
	link    string
	read    bool
}

type unclaimedDef struct {
	name             string
	desc             string
	website          string
	links            []nodeLink
	tags             []string
	lat              float64
	lng              float64
	address          string
	submissionSource string // defaults to "admin" if empty (matches admin-created unclaimed patches)
	submitterIdx     *int   // index into profileData.users; set for submission_source "community"
}

// ---------------------------------------------------------------------------
// Users — 30 realistic Lancaster community members
// ---------------------------------------------------------------------------

type userDef struct {
	email       string
	username    string
	displayName string
	bio         string
	role        string
	daysAgo     int
}

func (s *seeder) seedUsers() {
	users := s.profile.users

	for _, u := range users {
		id := auth.NewUUIDv7()
		createdAt := s.ts(u.daysAgo)
		apID := ap.UserAPID(ap.GetDomain(), id)
		_, err := s.db.Exec(`INSERT INTO users (id, email, username, display_name, bio, role, created_at, updated_at, ap_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, u.email, u.username, u.displayName, u.bio, u.role, createdAt, createdAt, apID)
		if err != nil {
			log.Fatalf("seed user %s: %v", u.username, err)
		}
		s.userIDs = append(s.userIDs, id)
	}
	s.stats.users = len(users)
}

// ---------------------------------------------------------------------------
// Tags
// ---------------------------------------------------------------------------

// seedTagMotifs pairs each seeded tag with its motif, mirroring what the
// 026 migration backfilled for pre-existing vocabularies. The seeder runs
// after migrations on a fresh database, so it must set motifs itself.
var seedTagMotifs = map[string]string{
	"visual-arts": "palette",
	"gallery":     "images",
	"music":       "musicNotes",
	"venue":       "buildings",
	"theater":     "maskHappy",
	"dance":       "sneaker",
	"film":        "filmSlate",
	"literary":    "bookOpen",
	"food":        "forkKnife",
	"craft":       "scissors",
	"community":   "usersThree",
	"education":   "gradCap",
	"sports":      "soccerBall",
	"tech":        "code",
	"wellness":    "heartbeat",
	"ceramics":    "paintBrush",
	"printmaking": "stamp",
	"radio":       "radio",
}

func (s *seeder) seedTags() {
	tags := s.profile.tags
	for _, name := range tags {
		id := auth.NewUUIDv7()
		var motif interface{}
		if m := seedTagMotifs[name]; m != "" {
			motif = m
		}
		_, err := s.db.Exec("INSERT INTO tags (id, name, motif) VALUES (?, ?, ?)", id, name, motif)
		if err != nil {
			log.Fatalf("seed tag %s: %v", name, err)
		}
	}
}

// ---------------------------------------------------------------------------
// Nodes — 25 patches representing Lancaster's grassroots ecosystem
// ---------------------------------------------------------------------------

type nodeDef struct {
	name             string
	slug             string
	description      string
	ownerIdx         int
	tags             []string
	lat, lng         float64
	membershipPolicy string
	address          string
	palette          string
	block            string
	// draftBlock is raw JSON for a drafted block (docs/adr/029); when set
	// it replaces palette/block entirely and bundle supplies the fabrics.
	draftBlock    string
	bundle        []string
	website       string
	links         []nodeLink
	followerPerms *followerPerms
}

type followerPerms struct {
	Events    bool `json:"events"`
	Proposals bool `json:"proposals"`
	Charters  bool `json:"charters"`
	Members   bool `json:"members"`
}

type nodeLink struct {
	URL   string `json:"url"`
	Label string `json:"label"`
}

func (s *seeder) seedNodes() {
	nodes := s.profile.nodes

	slugToID := make(map[string]string)
	for _, n := range nodes {
		id := auth.NewUUIDv7()
		slugToID[n.slug] = id

		appearanceJSON := appearanceFor(n)

		apID := ap.NodeAPID(ap.GetDomain(), id)

		createdAt := s.ts(s.rng.Intn(90) + 90)

		linksJSON := "[]"
		if len(n.links) > 0 {
			b, _ := json.Marshal(n.links)
			linksJSON = string(b)
		}

		var fpJSON *string
		if n.followerPerms != nil {
			b, _ := json.Marshal(n.followerPerms)
			s := string(b)
			fpJSON = &s
		}

		// Seeded patches are active, so they joined when they were made
		// (docs/adr/076). The unclaimed listings below stay NULL - a
		// directory row is not an arrival.
		// governance_config is deliberately absent from the INSERT: the cache
		// is filled from the forked rules file below, never hand-written. The
		// seed used to carry a JSON literal per membership policy, and the
		// invite-only one said "consensus" while the minimal template it
		// forked said "admin" — so a seeded band's proposals waited out a
		// voting window the rules editor never showed. The row briefly wears
		// migration 013's column default, exactly as a row does in CreateNode.
		// The two exposure controls, stated rather than inherited
		// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
		// Both are 'everyone' here for docs/adr/036's reason: demo data
		// exists to be read by a signed-out visitor, and a seeded quilt whose
		// every roster and record is withheld demonstrates nothing. That is a
		// choice this fiction makes out loud, not the default a real patch
		// gets — migration 069's column DEFAULT still says 'everyone' and
		// would have supplied one of these silently, which is the whole trap.
		_, err := s.db.Exec(`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, visibility, membership_policy, appearance, created_at, updated_at, activated_at, status, ap_id, website, links, follower_permissions, public_member_list, public_governance_record)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'public', ?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, 'everyone', 'everyone')`,
			id, s.userIDs[n.ownerIdx], n.name, n.slug, n.description,
			n.lat, n.lng, n.address, n.membershipPolicy, appearanceJSON, createdAt, createdAt, createdAt, apID, n.website, linksJSON, fpJSON)
		if err != nil {
			log.Fatalf("seed node %s: %v", n.slug, err)
		}

		// Fork the governance repo, absorb the seed's membership choices into
		// the template's rules file, and sync the rules into the DB cache —
		// the same three steps CreateNode takes, so a seeded patch and a
		// patch made through the form agree with their own rules file in
		// the same way (docs/adr/041). Fatal rather than a warning: a demo
		// patch whose cache and rules file disagree is the bug this replaces.
		templateName := templateForPolicy(n.membershipPolicy)
		if err := governance.ForkForNode(s.dataDir, id, templateName); err != nil {
			log.Fatalf("governance fork for %s: %v", n.slug, err)
		}
		rules, err := governance.ReadRules(s.dataDir, id)
		if err != nil {
			log.Fatalf("read governance rules for %s: %v", n.slug, err)
		}
		rules.MembershipPolicy = n.membershipPolicy
		if n.followerPerms != nil {
			rules.FollowerPermissions = model.FollowerPermissions(*n.followerPerms)
		}
		if _, err := governance.WriteRules(s.dataDir, id, rules, "Membership choices from patch creation"); err != nil {
			log.Fatalf("absorb membership choices for %s: %v", n.slug, err)
		}
		if err := governance.SyncRulesToDB(s.db, s.dataDir, id); err != nil {
			log.Fatalf("sync governance rules for %s: %v", n.slug, err)
		}

		if _, err := s.db.Exec("UPDATE nodes SET governance_setup_complete = TRUE WHERE id = ?", id); err != nil {
			log.Fatalf("seed: mark governance setup complete: %v", err)
		}

		s.nodeIDs = append(s.nodeIDs, id)
		s.nodeSlugs[id] = n.slug

		for pos, tagName := range n.tags {
			var tagID string
			err := s.db.QueryRow("SELECT id FROM tags WHERE name = ?", tagName).Scan(&tagID)
			if err != nil {
				log.Fatalf("find tag %s: %v", tagName, err)
			}
			// Position is the priority order: the profile lists each patch's
			// defining tag first, and that tag derives the motif.
			if _, err := s.db.Exec("INSERT INTO node_tags (node_id, tag_id, position) VALUES (?, ?, ?)", id, tagID, pos); err != nil {
				log.Fatalf("seed: tag patch: %v", err)
			}
		}
	}
	s.stats.nodes = len(nodes)
}

// appearanceFor renders a patch's chosen tile appearance, or nil when the
// profile chose none for it.
//
// nil reaches the INSERT as SQL NULL, which is the unset state a patch made
// through the form carries (docs/adr/004) and the state most real patches
// stay in: Lancaster measured 54 of 58 patches unset on 2026-09-16. The
// seeder used to cycle a palette onto every patch, so a seeded quilt was
// 100% hand-styled and the hash-assignment branch of paletteForPatch
// (web/src/lib/quiltTheme.js) never rendered in local dev — the one path
// nobody could look at, in a frontend suite that asserts against source text
// and so cannot catch a rendering bug. The profile still pins an appearance
// on the handful of patches that exist to demonstrate one.
func appearanceFor(n nodeDef) interface{} {
	var appearance map[string]interface{}
	switch {
	case n.draftBlock != "":
		// A drafted block (docs/adr/029) replaces the curated pick.
		appearance = map[string]interface{}{"block": json.RawMessage(n.draftBlock)}
	case n.palette != "" || n.block != "" || len(n.bundle) > 0:
		appearance = map[string]interface{}{}
		if n.palette != "" {
			appearance["palette"] = n.palette
		}
		if n.block != "" {
			appearance["block"] = n.block
		}
	default:
		return nil
	}
	// A bundle rides with either kind of block: it names the fabrics, and a
	// curated block wears a custom cut as readily as a drafted one.
	if len(n.bundle) > 0 {
		appearance["bundle"] = n.bundle
	}
	b, err := json.Marshal(appearance)
	if err != nil {
		log.Fatalf("seed appearance for %s: %v", n.slug, err)
	}
	return string(b)
}

// templateForPolicy maps a seeded patch's membership policy to the governance
// template it forks. The mapping is the seed's own shorthand for "a band
// forks minimal, a co-op forks collaborative, everything else casual"; the
// rules in force come from the template, never from this file.
func templateForPolicy(policy string) string {
	switch policy {
	case "invite_only":
		return "minimal"
	case "approval_required":
		return "collaborative"
	}
	return "casual"
}

// ---------------------------------------------------------------------------
// Memberships — rich overlap creates meaningful affinity threads
// ---------------------------------------------------------------------------
