package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/eventsource"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// suggestedFeedProbeTimeout bounds the fetch a suggestion's feed gets. The
// person is waiting on the form, so the answer has to arrive or stop.
const suggestedFeedProbeTimeout = 10 * time.Second

// normalizeSuggestedFeedURL accepts what a calendar app hands people. Same
// two shapes CreateEventSource takes for an ics source: http(s) as given,
// and webcal rewritten to https, because teaching everyone to rewrite the
// scheme themselves is not a design. An atproto handle is deliberately not
// accepted here — that is a source a patch's keeper attaches, not a URL a
// stranger types into a suggestion.
func normalizeSuggestedFeedURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false
	}
	switch u.Scheme {
	case "http", "https":
		return raw, true
	case "webcal":
		u.Scheme = "https"
		return u.String(), true
	}
	return "", false
}

// attachSuggestedFeed turns a suggestion's stored feed URL into a real
// event_sources row on the patch that just published
// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md,
// decision 6). Type 'ics' exactly as CreateEventSource sets it: detection at
// sync time turns it into jsonld or squarespace if that is what the address
// turns out to be, and persists the answer.
//
// addedBy is whoever held standing at the moment the listing published — the
// suggester where the grant reached them, the reviewing admin otherwise. The
// vouch is theirs.
func attachSuggestedFeed(db *database.DB, r *http.Request, nodeID, feedURL, addedBy string) bool {
	sourceID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO event_sources (id, node_id, type, url, added_by) VALUES (?, ?, 'ics', ?, ?)`,
		sourceID, nodeID, feedURL, addedBy,
	); err != nil {
		return false
	}
	auth.LogAuditEvent(db, addedBy, "event_source.create", "event_source", sourceID,
		`{"url":`+jsonString(feedURL)+`}`, clientIP(r))
	// Not the request context: the sync must outlive this response.
	go func() {
		if err := eventsource.Sync(context.Background(), db, pkgNotifier, sourceID); err != nil {
			log.Printf("suggested feed: first sync of source %s: %v", sourceID, err)
		}
	}()
	return true
}

// SubmitPatch handles POST /api/v1/submissions.
// Community members submit places/orgs to add to the quilt.
// maxMissingTagsNote bounds the free-text "a tag I couldn't find" note on a
// suggestion. A few words is the expected answer; the bound is there so the
// review card stays a card.
const maxMissingTagsNote = 200

func SubmitPatch(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !cfg.Submissions.Enabled {
			http.Error(w, `{"error":"community submissions are disabled on this instance"}`, http.StatusForbidden)
			return
		}
		user := middleware.UserFromContext(r.Context())

		var req struct {
			Name        string           `json:"name"`
			Description string           `json:"description"`
			Website     string           `json:"website"`
			Links       []model.NodeLink `json:"links"`
			Address     string           `json:"address"`
			Latitude    *float64         `json:"latitude"`
			Longitude   *float64         `json:"longitude"`
			Tags        []string         `json:"tags"`
			// The calendar this place already publishes (docs/adr/2026-09-18-
			// trust-has-a-scope-and-a-suggestion-carries-its-calendar.md,
			// decision 6). Optional, and read here rather than at approval so
			// an address Patchwork cannot make sense of is refused while the
			// person who typed it is still looking at the screen.
			FeedURL string `json:"feed_url"`
			// Whether the place is a nonprofit, as the suggester understands
			// it (#448). Self-declared like everything else on a listing; the
			// reviewer sees it in the queue, and the owner who claims the
			// patch can change it at Settings -> Info.
			Nonprofit bool `json:"nonprofit"`
			// Whether AI wrote the description the suggester typed
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). They
			// answer for what they wrote and nothing else: a listing carries
			// no AI work declaration, which waits for whoever claims it.
			AIUse *string `json:"ai_use"`
			// A word the suggester looked for in the tag list and did not
			// find, in their own words, for the admin who reviews the
			// listing (docs/adr/2026-12-09-a-suggestion-can-name-a-word-the-
			// list-lacks.md). A note, never a tag: it does not pass through
			// resolveTagIDs and never reaches the tags table, so a typo in it
			// coins nothing. The admin reads it and decides at review.
			MissingTags string `json:"missing_tags"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		req.MissingTags = strings.TrimSpace(req.MissingTags)
		if utf8.RuneCountInString(req.MissingTags) > maxMissingTagsNote {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("missing tags note must be at most %d characters", maxMissingTagsNote))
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

		// Tags are optional, but any offered must come from the curated
		// vocabulary — validated the same way the admin create path does
		// (docs/adr/021); unknown tags are rejected rather than dropped, so
		// a submitter finds out immediately instead of the tag silently
		// vanishing.
		tagIDs, unknownTag := resolveTagIDs(db, req.Tags)
		if unknownTag != "" {
			writeJSONError(w, http.StatusBadRequest, "unknown tag: "+unknownTag)
			return
		}

		// Check for duplicate by slug.
		slug := uniqueSlug(db, generateSlug(req.Name))
		baseSlug := generateSlug(req.Name)
		var existingSlug string
		if err := db.QueryRow("SELECT slug FROM nodes WHERE slug = ? AND status IN ('active','unclaimed','pending_review')", baseSlug).Scan(&existingSlug); err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Printf("submit patch: checking for a similar name: %v", err)
			http.Error(w, `{"error":"failed to create submission"}`, http.StatusInternalServerError)
			return
		}
		if existingSlug != "" {
			writeJSONStatus(w, http.StatusConflict, map[string]interface{}{
				"error":         "a patch with a similar name already exists",
				"existing_slug": existingSlug,
			})
			return
		}

		// The feed is fetched last of the validations, because it is the only
		// one that costs a round trip: a name collision or an unknown tag
		// should answer without going out to somebody's calendar first.
		feedURL, feedCount := "", 0
		if strings.TrimSpace(req.FeedURL) != "" {
			normalized, ok := normalizeSuggestedFeedURL(req.FeedURL)
			if !ok {
				http.Error(w, `{"error":"feed url must be http(s)"}`, http.StatusBadRequest)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), suggestedFeedProbeTimeout)
			n, resolved, perr := eventsource.Probe(ctx, normalized)
			cancel()
			if perr != nil {
				// A news feed gets its own answer, because "could not read
				// a calendar" sends somebody to check an address that was
				// fine; what they need to hear is that it is the wrong kind.
				var newsFeed *eventsource.NewsFeedError
				if errors.As(perr, &newsFeed) {
					http.Error(w, `{"error":"that's a news feed, not a calendar. Try the site's events page or ICS link"}`, http.StatusBadRequest)
					return
				}
				http.Error(w, `{"error":"could not read a calendar at that address"}`, http.StatusBadRequest)
				return
			}
			feedURL, feedCount = resolved, n
		}

		// A quilt-wide trusted contributor's suggestion lands as a listing at
		// once (decision 4). ADR 026's own reasoning for the grant is that it
		// is the instance admin delegating their own queue, and the listing
		// queue is that same queue: nothing about a listing is owed to patch
		// admins, because there are none yet. The per-patch grant does not
		// reach this — a new suggestion is not the patch it names — which is
		// why this reads the flag and not userTrustedOn.
		trusted := user.TrustedContributor
		status := "pending_review"
		if cfg.Submissions.AutoApprove || trusted {
			status = "unclaimed"
		}

		// A listing that publishes now attaches its feed now; one that waits
		// for review parks the URL and the count on the row, for the admin to
		// read and decide. Nothing syncs a feed onto a patch nobody approved.
		//
		// The condition is "did this publish", not "is this person trusted",
		// because an instance running submissions.auto_approve has already
		// answered the approval question for every submission it takes. Were
		// it the narrower test, a feed suggested on such an instance would
		// park on a published listing and wait for a review that never comes:
		// a column nothing would ever read again.
		attachNow := status == "unclaimed" && feedURL != ""
		storedFeedURL, storedFeedCount := feedURL, feedCount
		if attachNow {
			storedFeedURL, storedFeedCount = "", 0
		}
		// The note is for a reviewer, so a listing that publishes now has
		// nobody to read it and keeps none. The form does not offer the
		// field to a quilt-wide trusted contributor for this reason.
		missingTags := req.MissingTags
		if status != "pending_review" {
			missingTags = ""
		}

		id := auth.NewUUIDv7()
		linksStr := "[]"
		if len(req.Links) > 0 {
			lb, _ := json.Marshal(req.Links)
			linksStr = string(lb)
		}

		apID := ap.NodeAPID(ap.GetDomain(), id)
		now := clock.Now()

		// The verification domain is a trust anchor (docs/adr/030): only a
		// trusted contributor's website auto-derives one. Ordinary community
		// submissions get none — the admin sets it at approval time.
		verificationDomain := ""
		if user.TrustedContributor {
			verificationDomain = deriveVerificationDomain(req.Website)
		}

		// The membership policy a listing is born with decides nothing while
		// it is a listing — an unclaimed patch takes followers only
		// (memberships.go) — so nobody is being asked this question here and
		// nobody could answer it: the submitter is not the patch. All this
		// value does is sit in the row until a claim activates it, and setup
		// asks the claimant and overwrites it (claims.go). It is invite_only
		// so that the one thing it can still do — decide the door for a path
		// that forgets to ask — fails closed. It was 'open', and a claimed
		// patch went live admitting anyone, chosen by nobody. Same at the
		// two admin-side listing inserts below.
		_, err := db.Exec(
			`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, website, links, visibility, membership_policy, status, submitted_by, submission_source, verification_domain, ap_id, created_at, updated_at, follower_permissions, suggested_feed_url, suggested_feed_count, nonprofit, ai_use, missing_tags)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'public', 'invite_only', ?, ?, 'community', ?, ?, ?, ?, '{}', ?, ?, ?, ?, ?)`,
			id, model.SystemUserID, req.Name, slug, req.Description, req.Latitude, req.Longitude, req.Address, req.Website, linksStr, status, user.ID, verificationDomain, apID, now, now, storedFeedURL, storedFeedCount, req.Nonprofit, aiAnswerValue(req.AIUse), missingTags,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create submission"}`, http.StatusInternalServerError)
			return
		}

		// Array order is the stored (priority) order — same as every other
		// tag-writing path (docs/adr/021).
		if len(tagIDs) > 0 {
			if err := setNodeTags(db, id, tagIDs); err != nil {
				log.Printf("submit patch: setting tags on %s: %v", id, err)
			}
		}

		// The details argument is the metadata one and the last is the IP —
		// this call had them the other way round, so every node.submit entry
		// ever written filed its status as an address and the address as its
		// metadata.
		details := map[string]any{"status": status}
		if trusted {
			details["trusted"] = true
		}
		auth.LogAuditEventJSON(db, user.ID, "node.submit", "node", id, details, clientIP(r))

		if attachNow {
			attachSuggestedFeed(db, r, id, feedURL, user.ID)
		}

		// Notify site admins about the new submission — unless there is
		// nothing to review, because a trusted contributor's listing is
		// already on the quilt. A queue notification pointing at an empty
		// queue is worse than silence.
		if !trusted {
			notify(notifications.Event{
				Type:     notifications.AdminSubmission,
				ActorID:  user.ID,
				EntityID: id,
				Title:    "New patch submission: " + req.Name,
				Link:     "/admin/review/submissions",
			})
		}

		resp := map[string]interface{}{
			"status": status,
		}
		if status == "unclaimed" {
			resp["node"] = map[string]string{"id": id, "slug": slug, "name": req.Name}
		} else {
			resp["message"] = "Submission sent for review"
			resp["id"] = id
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("submit patch: writing the answer: %v", err)
		}
	}
}

// notifySubmissionApproved tells the suggester their listing is on the quilt
// and what they now hold
// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md,
// decision 8).
//
// It states the standing rather than congratulating, because the standing is
// the actionable part: a person who suggested a venue in order to put its
// events up needs to know whether those events will queue. Approval used to
// notify site admins and nobody else, so the one person waiting on an answer
// was the one person not told.
func notifySubmissionApproved(submittedBy *string, reviewerID, nodeID, slug, name string, holdsTrust, feedAttached bool) {
	if submittedBy == nil {
		return
	}
	body := "Its events go through review."
	if holdsTrust {
		body = "You can add its events without review until its owner claims it."
	}
	if feedAttached {
		body += " Its feed is attached."
	}
	notify(notifications.Event{
		Type:     notifications.SubmissionApproved,
		NodeID:   nodeID,
		NodeSlug: slug,
		NodeName: name,
		ActorID:  reviewerID,
		TargetID: *submittedBy,
		EntityID: nodeID,
		Title:    name + " is on the quilt",
		Body:     body,
		Link:     weblink.Patch(slug),
	})
}

// CreateUnclaimedPatch handles POST /api/v1/admin/unclaimed.
// Admin directly creates an unclaimed patch.
func CreateUnclaimedPatch(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			Name               string           `json:"name"`
			Description        string           `json:"description"`
			Website            string           `json:"website"`
			VerificationDomain string           `json:"verification_domain"`
			Links              []model.NodeLink `json:"links"`
			Address            string           `json:"address"`
			Latitude           *float64         `json:"latitude"`
			Longitude          *float64         `json:"longitude"`
			Tags               []string         `json:"tags"`
			Nonprofit          bool             `json:"nonprofit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.Name == "" {
			http.Error(w, `{"error":"name is required"}`, http.StatusBadRequest)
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

		// Explicit domain wins; otherwise derive from the website the admin
		// supplied (shared platforms yield none — docs/adr/030).
		verificationDomain := deriveVerificationDomain(req.Website)
		if req.VerificationDomain != "" {
			d, err := validateExplicitDomain(req.VerificationDomain)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, err.Error())
				return
			}
			verificationDomain = d
		}

		id := auth.NewUUIDv7()
		slug := uniqueSlug(db, generateSlug(req.Name))

		linksStr := "[]"
		if len(req.Links) > 0 {
			lb, _ := json.Marshal(req.Links)
			linksStr = string(lb)
		}

		apID := ap.NodeAPID(ap.GetDomain(), id)
		now := clock.Now()

		_, err := db.Exec(
			`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, website, links, visibility, membership_policy, status, submitted_by, submission_source, verification_domain, ap_id, created_at, updated_at, follower_permissions, nonprofit)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'public', 'invite_only', 'unclaimed', ?, 'admin', ?, ?, ?, ?, '{}', ?)`,
			id, model.SystemUserID, req.Name, slug, req.Description, req.Latitude, req.Longitude, req.Address, req.Website, linksStr, user.ID, verificationDomain, apID, now, now, req.Nonprofit,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to create unclaimed patch"}`, http.StatusInternalServerError)
			return
		}

		// Assign tags if provided.
		for _, tagName := range req.Tags {
			var tagID string
			err := db.QueryRow("SELECT id FROM tags WHERE name = ?", tagName).Scan(&tagID)
			if err != nil {
				continue
			}
			if _, err := db.Exec("INSERT OR IGNORE INTO node_tags (node_id, tag_id) VALUES (?, ?)", id, tagID); err != nil {
				log.Printf("create unclaimed: tagging %s with %s: %v", id, tagName, err)
			}
		}

		auth.LogAuditEvent(db, user.ID, "node.create_unclaimed", "node", id, "", r.RemoteAddr)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(map[string]string{"id": id, "slug": slug, "name": req.Name, "status": "unclaimed"}); err != nil {
			log.Printf("create unclaimed: writing the answer: %v", err)
		}
	}
}

// BulkCreateUnclaimed handles POST /api/v1/admin/unclaimed/bulk.
func BulkCreateUnclaimed(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		var req struct {
			Nodes []struct {
				Name               string           `json:"name"`
				Description        string           `json:"description"`
				Website            string           `json:"website"`
				VerificationDomain string           `json:"verification_domain"`
				Links              []model.NodeLink `json:"links"`
				Address            string           `json:"address"`
				Latitude           *float64         `json:"latitude"`
				Longitude          *float64         `json:"longitude"`
				Tags               []string         `json:"tags"`
				Nonprofit          bool             `json:"nonprofit"`
			} `json:"nodes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		created := 0
		var errors []string
		now := clock.Now()

		for i, n := range req.Nodes {
			if n.Name == "" {
				errors = append(errors, fmt.Sprintf("item %d: name is required", i))
				continue
			}

			id := auth.NewUUIDv7()
			slug := uniqueSlug(db, generateSlug(n.Name))

			linksStr := "[]"
			if len(n.Links) > 0 {
				lb, _ := json.Marshal(n.Links)
				linksStr = string(lb)
			}

			verificationDomain := deriveVerificationDomain(n.Website)
			if n.VerificationDomain != "" {
				d, err := validateExplicitDomain(n.VerificationDomain)
				if err != nil {
					errors = append(errors, fmt.Sprintf("item %d (%s): %v", i, n.Name, err))
					continue
				}
				verificationDomain = d
			}

			apID := ap.NodeAPID(ap.GetDomain(), id)
			_, err := db.Exec(
				`INSERT INTO nodes (id, owner_id, name, slug, description, latitude, longitude, address, website, links, visibility, membership_policy, status, submitted_by, submission_source, verification_domain, ap_id, created_at, updated_at, follower_permissions, nonprofit)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'public', 'invite_only', 'unclaimed', ?, 'admin', ?, ?, ?, ?, '{}', ?)`,
				id, model.SystemUserID, n.Name, slug, n.Description, n.Latitude, n.Longitude, n.Address, n.Website, linksStr, user.ID, verificationDomain, apID, now, now, n.Nonprofit,
			)
			if err != nil {
				errors = append(errors, fmt.Sprintf("item %d (%s): %v", i, n.Name, err))
				continue
			}

			for _, tagName := range n.Tags {
				var tagID string
				if db.QueryRow("SELECT id FROM tags WHERE name = ?", tagName).Scan(&tagID) == nil {
					if _, err := db.Exec("INSERT OR IGNORE INTO node_tags (node_id, tag_id) VALUES (?, ?)", id, tagID); err != nil {
						log.Printf("bulk create unclaimed: tagging %s with %s: %v", id, tagName, err)
					}
				}
			}
			created++
		}

		auth.LogAuditEventJSON(db, user.ID, "node.bulk_create_unclaimed", "", "", map[string]any{"created": created}, r.RemoteAddr)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"created": created,
			"errors":  errors,
		}); err != nil {
			log.Printf("bulk create unclaimed: writing the answer: %v", err)
		}
	}
}
