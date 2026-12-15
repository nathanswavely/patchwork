package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// CreateNode handles POST /api/v1/nodes.
func CreateNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			Name                string                     `json:"name"`
			Description         string                     `json:"description"`
			Latitude            *float64                   `json:"latitude"`
			Longitude           *float64                   `json:"longitude"`
			Address             string                     `json:"address"`
			Website             string                     `json:"website"`
			Links               []model.NodeLink           `json:"links"`
			Visibility          string                     `json:"visibility"`
			MembershipPolicy    string                     `json:"membership_policy"`
			Appearance          interface{}                `json:"appearance"`
			Template            string                     `json:"template"`
			FollowerPermissions *model.FollowerPermissions `json:"follower_permissions"`
			Tags                []string                   `json:"tags"`
			// SuggestTags carries words that are not in the vocabulary yet
			// (docs/adr/114). Separate from Tags on purpose: an unknown name
			// in Tags stays a 400 everywhere, so a typo never coins a word.
			SuggestTags []string `json:"suggest_tags"`
			// The two exposure controls, taken at creation rather than only
			// from Patch Settings afterwards
			// (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
			// A control a patch can only reach after it exists is one most
			// patches never reach, which is how rosters stayed public here
			// without anybody deciding they should be.
			//
			// Pointers because "" and "absent" have to differ: an omitted
			// field takes the closed default, and a client that sends a
			// value gets it validated rather than silently replaced.
			PublicMemberList       *string `json:"public_member_list"`
			PublicGovernanceRecord *string `json:"public_governance_record"`
			// Whether the organisation says it is a nonprofit (#448). A
			// plain bool: absent and false mean the same thing here, since
			// a patch being created has no earlier answer to keep.
			Nonprofit bool `json:"nonprofit"`
			// Whether AI made the description, and whether the patch's work
			// relies heavily on AI, which is a declaration and not a label
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). A
			// patch is created without an image, so there is no image
			// answer to take here.
			AIUse  *string `json:"ai_use"`
			AIWork *bool   `json:"ai_work"`
			// The clock this patch keeps (docs/adr/2026-11-11-a-patch-is-asked-its-timezone-when-it-is-made.md).
			// Asked at creation because a patch born without one keeps the
			// quilt's, which on a fresh instance is UTC, and its first event
			// lands at the hour nobody lives in. Empty still means "follow
			// the quilt", exactly as it does in Patch Settings.
			Timezone string `json:"timezone"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Name == "" {
			http.Error(w, `{"error":"name is required"}`, http.StatusBadRequest)
			return
		}
		if msg := checkAIAnswer(db, "ai_use", req.AIUse); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}
		// Website and links render as hrefs (node_links.go).
		var linkMsg string
		if req.Website, linkMsg = normalizeLinkURL(req.Website); linkMsg != "" {
			writeJSONError(w, http.StatusBadRequest, linkMsg)
			return
		}
		if req.Links, linkMsg = normalizeNodeLinks(req.Links); linkMsg != "" {
			writeJSONError(w, http.StatusBadRequest, linkMsg)
			return
		}
		// The same check, and the same correction, Patch Settings gives:
		// a place name, never a fixed offset like EST (F-074).
		req.Timezone = strings.TrimSpace(req.Timezone)
		if req.Timezone != "" && !settings.ValidTimezone(req.Timezone) {
			writeJSONError(w, http.StatusBadRequest, settings.BadTimezoneMessage)
			return
		}
		var timezone interface{}
		if req.Timezone != "" {
			timezone = req.Timezone
		}
		if req.Visibility == "" {
			req.Visibility = "public"
		}
		if req.MembershipPolicy == "" {
			req.MembershipPolicy = "open"
		}
		if !oneOf(req.Visibility, nodeVisibilities) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("visibility must be one of %s",
				strings.Join(nodeVisibilities, ", ")))
			return
		}
		// Both default closed. The patch opens them by an act, which is the
		// whole point of the ADR: the default now matches what admins
		// already assumed it was.
		publicMemberList := defaultPublicMemberList
		if req.PublicMemberList != nil {
			publicMemberList = *req.PublicMemberList
		}
		if !oneOf(publicMemberList, publicMemberListStates) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("public_member_list must be one of %s",
				strings.Join(publicMemberListStates, ", ")))
			return
		}
		publicGovernanceRecord := defaultPublicGovernanceRecord
		if req.PublicGovernanceRecord != nil {
			publicGovernanceRecord = *req.PublicGovernanceRecord
		}
		if !oneOf(publicGovernanceRecord, publicGovernanceRecordStates) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("public_governance_record must be one of %s",
				strings.Join(publicGovernanceRecordStates, ", ")))
			return
		}
		if !oneOf(req.MembershipPolicy, membershipPolicies) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("membership_policy must be one of %s",
				strings.Join(membershipPolicies, ", ")))
			return
		}

		if req.Latitude != nil {
			if _, err := validateCoordinate("latitude", *req.Latitude); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if req.Longitude != nil {
			if _, err := validateCoordinate("longitude", *req.Longitude); err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
		}

		id := auth.NewUUIDv7()
		slug := uniqueSlug(db, generateSlug(req.Name))

		linksStr := "[]"
		if len(req.Links) > 0 {
			lb, _ := json.Marshal(req.Links)
			linksStr = string(lb)
		}

		fpStr := "{}"
		if req.FollowerPermissions != nil {
			fb, _ := json.Marshal(req.FollowerPermissions)
			fpStr = string(fb)
		}

		appearanceStr, apErr := normalizeAppearance(req.Appearance)
		if apErr != nil {
			writeJSONError(w, http.StatusBadRequest, apErr.Error())
			return
		}

		// Set when a suggestion could not be taken (an already-declined word).
		// The patch itself is created regardless; this is reported alongside.
		var suggestWarning string

		// Tags come from the curated vocabulary only; validate before insert.
		// A word that is not in it travels in suggest_tags instead, so a typo
		// here stays an immediate error rather than quietly coining
		// vocabulary (docs/adr/114).
		tagIDs, unknownTag := resolveTagIDs(db, req.Tags)
		if unknownTag != "" {
			writeJSONError(w, http.StatusBadRequest, "unknown tag: "+unknownTag)
			return
		}

		apID := ap.NodeAPID(ap.GetDomain(), id)
		// A patch created here is active from the first moment, so this is
		// when it joined the quilt (docs/adr/076). Submitted listings take a
		// different path and stay NULL until a claim completes.
		activatedAt := clock.Now()
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to create node"}`, http.StatusInternalServerError)
			return
		}
		if _, err := tx.Exec(
			`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, timezone, website, links, follower_permissions, visibility, membership_policy, appearance, ap_id, activated_at, public_member_list, public_governance_record, nonprofit, ai_use, ai_work)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, user.ID, req.Name, slug, req.Description, req.Latitude, req.Longitude, req.Address, timezone, req.Website, linksStr, fpStr, req.Visibility, req.MembershipPolicy, appearanceStr, apID, activatedAt, publicMemberList, publicGovernanceRecord, req.Nonprofit, aiAnswerValue(req.AIUse), req.AIWork,
		); err != nil {
			_ = tx.Rollback()
			http.Error(w, `{"error":"failed to create node"}`, http.StatusInternalServerError)
			return
		}

		// Array order is the stored order — the admin's priority order
		// (first motif-bearing tag derives the motif; docs/adr/021).
		if len(tagIDs) > 0 {
			if err := setNodeTagsQ(tx, id, tagIDs); err != nil {
				_ = tx.Rollback()
				http.Error(w, `{"error":"failed to create node"}`, http.StatusInternalServerError)
				return
			}
		}

		// Auto-create admin membership for the creator inside the same
		// transaction so a patch is never created without its founding admin.
		memID := auth.NewUUIDv7()
		if _, err := tx.Exec(
			`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, 'admin', 'active')`,
			memID, user.ID, id,
		); err != nil {
			_ = tx.Rollback()
			http.Error(w, `{"error":"failed to create node"}`, http.StatusInternalServerError)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, `{"error":"failed to create node"}`, http.StatusInternalServerError)
			return
		}

		// Generate keypair for ActivityPub federation.
		if _, _, err := ap.EnsureNodeKeypair(db, id); err != nil {
			log.Printf("create node: federation keypair for %s: %v", id, err)
		}

		// Suggested tags are attached after the picked ones, so a word still
		// awaiting review never wins motif derivation (docs/adr/114). The
		// patch is already created at this point: a word an admin declined is
		// reported, not a reason to fail the whole creation.
		if len(req.SuggestTags) > 0 {
			if coined, serr := suggestTagsForNode(db, id, user.ID, req.SuggestTags); serr != "" {
				suggestWarning = serr
			} else if coined > 0 {
				notifyAdminsOfTagSuggestion(strings.Join(req.SuggestTags, ", "), user.ID)
			}
		}

		// Fork governance repo for the new patch, absorb the creation form's
		// membership choices into the template's rules file, and sync the
		// rules into the DB cache. Without the sync, the rules in force are
		// invisible to every DB read path — the gap that left admin-decides
		// patches waiting out voting windows (docs/adr/041). Skipped entirely
		// when the fork fails; the startup backfill heals such nodes later.
		//
		// The fork comes before the lining, the order patch setup already
		// uses (claims.go): CreateDefaultLining mirrors the lining into the
		// repo, and there was no repo yet, so every creation logged a git
		// warning for a mirror the fork's own first commit then supplied.
		dataDir := governance.GetDataDir()
		if err := governance.ForkForNode(dataDir, id, req.Template); err != nil {
			log.Printf("warning: governance fork for node %s: %v", id, err)
			// Still cache complete default rules on the row — the INSERT
			// above leaves the column default, which predates the leadership
			// fields (migration 041). The startup backfill heals the git side
			// once the repo can be created.
			if err := governance.SyncConfigToDB(db, dataDir, id); err != nil {
				log.Printf("warning: governance config sync for node %s: %v", id, err)
			}
		} else {
			if rules, err := governance.ReadRules(dataDir, id); err == nil {
				rules.MembershipPolicy = req.MembershipPolicy
				if req.FollowerPermissions != nil {
					rules.FollowerPermissions = *req.FollowerPermissions
				}
				if _, err := governance.WriteRules(dataDir, id, rules, "Membership choices from patch creation"); err != nil {
					log.Printf("warning: absorb creation choices for node %s: %v", id, err)
				}
			}
			if err := governance.SyncRulesToDB(db, dataDir, id); err != nil {
				log.Printf("warning: sync governance rules for node %s: %v", id, err)
			}
		}

		// Auto-create default governance doc (lining). After the fork, so
		// the repo it mirrors into exists. Then the template's own
		// documents, which the fork has already written into the repo.
		CreateDefaultLining(db, id, user.ID)
		CreateTemplateDocs(db, id, req.Template, user.ID)

		// A patch born under an elected template adopts elected leadership
		// at birth. It does not hold an election at birth (docs/adr/098):
		// docs/adr/051's "adoption starts an election" is for a community
		// that already exists, and a founder alone has nobody to elect from
		// — the contest was one seat, opened the day the page was made,
		// attributed to the founder, and one the founder could not vote in.
		// The founder is seated for one term instead, and the calendar opens
		// the first real election a lead time before that term ends, as it
		// opens every one after. Silent on every other template and where
		// the venue is elsewhere.
		SeatFounder(db, id, user.ID, clientIP(r))

		auth.LogAuditEvent(db, user.ID, "node.create", "node", id, "{}", clientIP(r))
		auth.LogAuditEvent(db, user.ID, "membership.join", "membership", memID, `{"role":"admin","auto":true}`, clientIP(r))

		var n model.Node
		var linksJSON, fpJSON, gcJSON, apJSON string
		if err := db.QueryRow(
			`SELECT id, owner_id, name, slug, description, latitude, longitude, address, COALESCE(timezone,'') AS timezone, website, COALESCE(image_url,''), COALESCE(image_alt,''), COALESCE(links,'[]'), COALESCE(follower_permissions,'{}'), COALESCE(governance_config,'{}'), visibility, membership_policy, COALESCE(appearance,''), founded_at, nonprofit, ai_use, image_ai, ai_work, created_at, updated_at
			 FROM nodes WHERE id = ?`, id,
		).Scan(&n.ID, &n.OwnerID, &n.Name, &n.Slug, &n.Description, &n.Latitude, &n.Longitude, &n.Address, &n.Timezone, &n.Website, &n.ImageURL, &n.ImageAlt, &linksJSON, &fpJSON, &gcJSON, &n.Visibility, &n.MembershipPolicy, &apJSON, &n.FoundedAt, &n.Nonprofit, &n.AIUse, &n.ImageAI, &n.AIWork, &n.CreatedAt, &n.UpdatedAt); err != nil {
			// The patch is already made, so a 500 here would tell the client
			// it failed and invite a retry under a second slug. Answer with
			// what is known; the page reads the patch again anyway.
			log.Printf("create node %s: read the node back: %v", id, err)
			n.ID, n.Slug, n.Name = id, slug, req.Name
		}
		scanNodeLinks(linksJSON, &n)
		scanFollowerPermissions(fpJSON, &n)
		scanGovernanceConfig(gcJSON, &n)
		scanAppearance(apJSON, &n)
		n.Tags = nodeTagNames(db, id)
		// The creator is this patch's admin by construction, so the chips
		// they just proposed come straight back.
		n.PendingTags = nodePendingTagNames(db, id)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if suggestWarning != "" {
			var payload map[string]interface{}
			if b, err := json.Marshal(n); err == nil {
				if err := json.Unmarshal(b, &payload); err == nil {
					payload["tag_warning"] = suggestWarning
					if err := json.NewEncoder(w).Encode(payload); err != nil {
						log.Printf("create node: writing the answer: %v", err)
					}
					return
				}
			}
		}
		if err := json.NewEncoder(w).Encode(n); err != nil {
			log.Printf("create node: writing the answer: %v", err)
		}
	}
}

// validateFoundedAt checks a founding date (docs/adr/098): YYYY-MM-DD, and
// not after today in UTC. Returns "" when it is acceptable.
func validateFoundedAt(v string) string {
	d, err := time.Parse("2006-01-02", v)
	if err != nil || d.Format("2006-01-02") != v {
		return "founded_at must be a date like 2015-06-01"
	}
	if d.After(time.Now().UTC()) {
		return "founded_at cannot be in the future"
	}
	return ""
}
