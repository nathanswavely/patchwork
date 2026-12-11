package handler

// Claiming an unclaimed patch (docs/adr/030). A claim is an assertion of
// ownership pending proof, never a reservation: claims on the same patch run
// concurrently, one open claim per user per patch, first proof wins. All
// self-service verification (dns, meta_tag, email) anchors on the node's
// verification_domain — a domain vetted through admin/trusted paths — never
// on the cosmetic website field.

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/atproto"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/mail"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/notifications"
	"github.com/patchwork-toolkit/patchwork/internal/safehttp"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
	"golang.org/x/net/html"
)

// setupWindow is how long a verified or approved claim remains a valid,
// unused right to enter patch setup before it lapses and the patch becomes
// claimable again (docs/adr/039).
const setupWindow = 14 * 24 * time.Hour

// External lookups used by claim verification, swappable in tests.
// ClaimHTTPClient is SSRF-guarded: meta_tag verification fetches a page on
// the claimed domain, a URL someone outside the instance influences.
var (
	ClaimLookupTXT  func(domain string) ([]string, error)                = net.LookupTXT
	ClaimHTTPClient                                                      = safehttp.NewClient(10 * time.Second)
	ClaimSendMail   func(cfg config.SMTP, to []string, msg []byte) error = mail.Send
)

const (
	claimEmailTokenTTL   = 24 * time.Hour
	claimEmailSendLimit  = 3
	claimEmailSendWindow = 24 * time.Hour
)

// sharedPlatformDomains can never anchor ownership proof: controlling a
// mailbox or page on a shared platform proves nothing about the org. A
// small org's "website" is often a Facebook page — auto-derivation must
// refuse these. Matched with subdomains (myband.bandcamp.com counts).
var sharedPlatformDomains = []string{
	// mail providers
	"gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "live.com",
	"msn.com", "yahoo.com", "aol.com", "icloud.com", "me.com", "mac.com",
	"proton.me", "protonmail.com", "pm.me", "zoho.com", "mail.com",
	"gmx.com", "gmx.net", "yandex.com", "fastmail.com",
	// social + link-in-bio
	"facebook.com", "fb.com", "instagram.com", "threads.net", "twitter.com",
	"x.com", "tiktok.com", "youtube.com", "youtu.be", "linkedin.com",
	"linktr.ee", "beacons.ai", "carrd.co", "bio.link", "tumblr.com",
	"discord.gg", "discord.com", "t.me", "bsky.app",
	// music/creator platforms
	"bandcamp.com", "soundcloud.com", "spotify.com", "patreon.com",
	"substack.com", "medium.com", "eventbrite.com", "meetup.com",
	// site builders' shared hosts
	"wordpress.com", "blogspot.com", "wixsite.com", "weebly.com",
	"squarespace.com", "godaddysites.com", "github.io", "gitlab.io",
	"netlify.app", "vercel.app", "pages.dev", "neocities.org",
	// shorteners
	"bit.ly", "tinyurl.com",
}

// normalizeDomain reduces a URL or bare host to a lowercase hostname:
// scheme, path, port, and a leading www. are stripped.
func normalizeDomain(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := u.Hostname()
	host = strings.TrimPrefix(host, "www.")
	if !strings.Contains(host, ".") {
		return "" // "localhost" and friends can't anchor anything
	}
	return host
}

func isSharedPlatformDomain(domain string) bool {
	for _, blocked := range sharedPlatformDomains {
		if domain == blocked || strings.HasSuffix(domain, "."+blocked) {
			return true
		}
	}
	return false
}

// deriveVerificationDomain derives a trust anchor from a website URL supplied
// through an admin/trusted path. Shared platforms yield "" — no anchor.
func deriveVerificationDomain(website string) string {
	domain := normalizeDomain(website)
	if domain == "" || isSharedPlatformDomain(domain) {
		return ""
	}
	return domain
}

// validateExplicitDomain checks a domain an admin typed in directly.
// Empty is valid (it clears the anchor).
func validateExplicitDomain(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	domain := normalizeDomain(raw)
	if domain == "" {
		return "", fmt.Errorf("not a valid domain")
	}
	if isSharedPlatformDomain(domain) {
		return "", fmt.Errorf("shared platforms like %s cannot anchor ownership verification", domain)
	}
	return domain, nil
}

// BackfillVerificationDomains runs once at startup: unclaimed patches created
// through admin paths before migration 031 get their verification_domain
// derived from their website. NULL means "never processed" — after this pass
// the row holds either a domain or the empty string and is never touched
// again, so an admin clearing the field later sticks.
func BackfillVerificationDomains(db *database.DB) {
	rows, err := db.Query(
		`SELECT id, COALESCE(website,'') FROM nodes
		 WHERE verification_domain IS NULL AND status = 'unclaimed'
		   AND submission_source IN ('admin','agent')`,
	)
	if err != nil {
		log.Printf("claims: verification domain backfill query: %v", err)
		return
	}
	type row struct{ id, website string }
	var pending []row
	for rows.Next() {
		var r row
		if rows.Scan(&r.id, &r.website) == nil {
			pending = append(pending, r)
		}
	}
	rows.Close()

	for _, r := range pending {
		db.Exec("UPDATE nodes SET verification_domain = ? WHERE id = ?", deriveVerificationDomain(r.website), r.id)
	}
	if len(pending) > 0 {
		log.Printf("claims: backfilled verification domains for %d unclaimed patches", len(pending))
	}
}

// claimResolver wires the atproto resolver to the same swappable seams the
// other claim methods use, so a test that stubs DNS stubs this too.
func claimResolver() atproto.Resolver {
	return atproto.Resolver{
		LookupTXT: func(domain string) ([]string, error) { return ClaimLookupTXT(domain) },
		Get:       ClaimHTTPClient.Get,
	}
}

// claimMethodsFor reports which claim methods a patch currently supports.
func claimMethodsFor(verificationDomain string, cfg *config.Config) map[string]bool {
	hasDomain := verificationDomain != ""
	return map[string]bool{
		"dns":      hasDomain,
		"meta_tag": hasDomain,
		// docs/adr/062: the handle IS the vetted domain, so this needs no
		// anchor the other domain methods don't already have.
		"did":   hasDomain,
		"email": hasDomain && cfg.SMTP.Configured(),
		"admin": true,
	}
}

// claimInstructions builds the method-specific instruction fields shared by
// RequestClaim and MyClaim responses.
func claimInstructions(method, token, verificationDomain, email string, resp map[string]interface{}) {
	switch method {
	case "dns":
		resp["instructions"] = fmt.Sprintf("Add a TXT record on %s with the value: patchwork-verify=%s", verificationDomain, token)
		resp["record_value"] = "patchwork-verify=" + token
	case "meta_tag":
		resp["instructions"] = fmt.Sprintf(`Add this tag to the <head> of https://%s: <meta name="patchwork-verify" content="%s">`, verificationDomain, token)
		resp["meta_content"] = token
	case "did":
		resp["instructions"] = fmt.Sprintf("Point the atproto handle %s at a did:web identity, and have that DID document list at://%s in alsoKnownAs.", verificationDomain, verificationDomain)
	case "email":
		resp["instructions"] = fmt.Sprintf("We sent a verification link to %s. It expires in 24 hours.", email)
	case "admin":
		resp["instructions"] = "Your claim has been submitted for admin review. You'll be notified when it's resolved."
	}
}

// claimEmailURL builds the SPA link mailed (or logged) for email claims.
// Same shape as magicLinkURL: public domain when configured, localhost in dev.
func claimEmailURL(domain, port, token string) string {
	if domain != "" {
		return fmt.Sprintf("https://%s/claims/verify-email?token=%s", domain, token)
	}
	if port == "" {
		port = "8080"
	}
	return fmt.Sprintf("http://localhost:%s/claims/verify-email?token=%s", port, token)
}

// sendClaimEmail delivers the verification link. Without SMTP the link is
// printed to the server log, mirroring magic links (the UI hides the email
// method on SMTP-less instances, so this path is dev and operators only).
func sendClaimEmail(cfg *config.Config, to, nodeName, token string) {
	link := claimEmailURL(cfg.Instance.Domain, cfg.Server.Port, token)

	if !cfg.SMTP.Configured() {
		log.Printf("\n\033[1;36m✉  Claim verification link for %s (%s):\033[0m\n   \033[4m%s\033[0m\n", to, nodeName, link)
		return
	}

	subject := fmt.Sprintf("Verify your claim of %s", nodeName)
	body := fmt.Sprintf(
		`<!DOCTYPE html><html><body style="font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif; max-width: 560px; margin: 0 auto; padding: 20px;">`+
			`<h2 style="margin: 0 0 12px; font-size: 18px; color: #1a1a1a;">Verify your claim of %s</h2>`+
			`<p style="color: #444; font-size: 14px; line-height: 1.5;">Someone (hopefully you) is claiming this listing on %s. If that's you, confirm with the button below. The link expires in 24 hours.</p>`+
			`<p><a href="%s" style="display: inline-block; padding: 10px 20px; background: #5B21B6; color: #fff; text-decoration: none; border-radius: 4px; font-size: 14px;">Confirm claim</a></p>`+
			`<p style="font-size: 12px; color: #999;">If you didn't expect this email, you can ignore it — nothing happens without the confirmation.</p>`+
			`</body></html>`,
		escapeHTMLClaims(nodeName), escapeHTMLClaims(cfg.Instance.Name), link,
	)
	msg := fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/html; charset=UTF-8\r\nMIME-Version: 1.0\r\n\r\n%s",
		cfg.SMTP.From, to, subject, body,
	)
	if err := ClaimSendMail(cfg.SMTP, []string{to}, []byte(msg)); err != nil {
		log.Printf("claims: verification email to %s failed: %v", to, err)
	}
}

func escapeHTMLClaims(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

// claimNodeStillUnclaimed scopes a claim row to a patch that has not been
// activated yet. A claim row stays 'approved' after setup completes — the
// node's status is what records that setup happened (docs/adr/039) — so
// 'approved' on its own means "cleared review", never "still awaiting
// setup". Every reader and every sweeper of the awaiting-setup state has to
// ask the node, or a finished claim reads as one still owed.
const claimNodeStillUnclaimed = `EXISTS (SELECT 1 FROM nodes n2 WHERE n2.id = claim_requests.node_id AND n2.status = 'unclaimed')`

// expirePastDueApprovedClaims lazily moves any approved claim on a node
// whose setup window has passed to 'expired' (docs/adr/039). There is no
// standing worker for this — a claim only needs to be honest at the moments
// something reads or acts on it, so this runs inline wherever that happens
// (RequestClaim, MyClaim; SetupClaim does its own check so it can respond
// with the specific 410).
//
// Scoped to a patch still unclaimed: a claim that already ran setup has not
// lapsed, it succeeded, and relabelling it 'expired' once its window passes
// would file a completed claim as a failed one.
func expirePastDueApprovedClaims(db *database.DB, nodeID string) {
	now := clock.Now()
	db.Exec(
		`UPDATE claim_requests SET status = 'expired', updated_at = ?
		 WHERE node_id = ? AND status = 'approved' AND setup_expires_at IS NOT NULL AND setup_expires_at < ?
		   AND `+claimNodeStillUnclaimed,
		now, nodeID, now,
	)
}

// expireAllPastDueApprovedClaims is the same lazy sweep across every node,
// for the two surfaces that list claims they did not arrive at through one
// patch: the admin queue's awaiting-setup section and MyClaims. Those read
// claims in bulk, so there is no single nodeID to scope to, and an approved
// row whose window has closed must not be listed as still awaiting anybody.
func expireAllPastDueApprovedClaims(db *database.DB) {
	now := clock.Now()
	db.Exec(
		`UPDATE claim_requests SET status = 'expired', updated_at = ?
		 WHERE status = 'approved' AND setup_expires_at IS NOT NULL AND setup_expires_at < ?
		   AND `+claimNodeStillUnclaimed,
		now, now,
	)
}

// RequestClaim handles POST /api/v1/nodes/{slug}/claim.
func RequestClaim(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		var nodeID, nodeStatus, nodeName, verificationDomain string
		err := db.QueryRow(
			"SELECT id, status, name, COALESCE(verification_domain,'') FROM nodes WHERE slug = ? AND removed_at IS NULL", slug,
		).Scan(&nodeID, &nodeStatus, &nodeName, &verificationDomain)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if nodeStatus != "unclaimed" {
			http.Error(w, `{"error":"this patch is not available for claiming"}`, http.StatusBadRequest)
			return
		}

		// An approved claim is a single-use right to enter setup, not a
		// reservation held forever — expire it first so a lapsed claim never
		// blocks a fresh one (docs/adr/039).
		expirePastDueApprovedClaims(db, nodeID)
		var approvedOpen int
		db.QueryRow("SELECT COUNT(*) FROM claim_requests WHERE node_id = ? AND status = 'approved'", nodeID).Scan(&approvedOpen)
		if approvedOpen > 0 {
			http.Error(w, `{"error":"this patch has an approved claim awaiting setup"}`, http.StatusConflict)
			return
		}

		// One open claim per user per patch — other people's claims never
		// block yours (docs/adr/030).
		var mine int
		db.QueryRow("SELECT COUNT(*) FROM claim_requests WHERE node_id = ? AND user_id = ? AND status = 'pending'", nodeID, user.ID).Scan(&mine)
		if mine > 0 {
			http.Error(w, `{"error":"you already have an open claim for this patch"}`, http.StatusConflict)
			return
		}

		var req struct {
			Method   string `json:"method"`   // dns, meta_tag, email, admin
			Evidence string `json:"evidence"` // for admin method
			Email    string `json:"email"`    // for email method
			// IntroToken is the claim shortcut a sent intro carried
			// (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md,
			// decision 6). It stands in for the email leg: the message
			// went to an address at the verification domain, and
			// whoever followed its link holds that mailbox.
			IntroToken string `json:"intro_token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		if req.IntroToken != "" {
			// The token vouches for the address; the account is whoever is
			// signed in and followed the link. Nothing here signs anyone
			// in, and the token is spent before the claim is approved, so
			// it can approve at most one.
			claimEmail, ok := consumeIntroToken(db, nodeID, req.IntroToken)
			if !ok {
				http.Error(w, `{"error":"this intro link is invalid, expired, or already used. Claim the patch another way"}`, http.StatusBadRequest)
				return
			}
			id := auth.NewUUIDv7()
			now := clock.Now()
			if _, err := db.Exec(
				`INSERT INTO claim_requests (id, node_id, user_id, method, evidence, verification_token, email, created_at, updated_at)
				 VALUES (?, ?, ?, 'email', 'intro link', '', ?, ?, ?)`,
				id, nodeID, user.ID, claimEmail, now, now,
			); err != nil {
				if strings.Contains(err.Error(), "UNIQUE") {
					http.Error(w, `{"error":"you already have an open claim for this patch"}`, http.StatusConflict)
					return
				}
				http.Error(w, `{"error":"failed to create claim"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "node.claim_requested", "node", nodeID, map[string]any{"method": "intro"}, r.RemoteAddr)
			if err := approveClaim(db, id, user.ID, r.RemoteAddr); err != nil {
				http.Error(w, `{"error":"failed to approve claim"}`, http.StatusInternalServerError)
				return
			}
			writeJSONStatus(w, http.StatusCreated, map[string]interface{}{
				"id":             id,
				"method":         "email",
				"status":         "approved",
				"setup_required": true,
			})
			return
		}

		validMethods := map[string]bool{"dns": true, "meta_tag": true, "did": true, "email": true, "admin": true}
		if !validMethods[req.Method] {
			http.Error(w, `{"error":"method must be dns, meta_tag, did, email, or admin"}`, http.StatusBadRequest)
			return
		}

		// Self-service methods prove control of the vetted domain; without
		// one there is nothing to prove against.
		if req.Method != "admin" && verificationDomain == "" {
			http.Error(w, `{"error":"this patch has no verified domain. Choose admin review"}`, http.StatusBadRequest)
			return
		}

		claimEmail := ""
		var emailExpiry interface{}
		if req.Method == "email" {
			// Same canonicalization and grammar as the sign-in path
			// (internal/auth/email.go), rather than a second inline
			// lowercase and an "@ is somewhere in the middle" test. The old
			// check leaned entirely on the domain comparison below to throw
			// out malformed input, which it did — but only by accident of
			// where the last '@' happened to fall.
			var err error
			claimEmail, err = auth.NormalizeEmail(req.Email)
			if err != nil {
				http.Error(w, `{"error":"a valid email address is required for email verification"}`, http.StatusBadRequest)
				return
			}
			// NormalizeEmail returns a bare parseable address or an error, so
			// there is an '@' here with something on both sides. The domain
			// is what follows the last one — the ownership anchor, and the
			// only part that proves anything.
			at := strings.LastIndex(claimEmail, "@")
			if claimEmail[at+1:] != verificationDomain {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("the email must be at @%s", verificationDomain))
				return
			}
			emailExpiry = clock.Format(time.Now().Add(claimEmailTokenTTL))
		}

		tokenBytes := make([]byte, 16)
		rand.Read(tokenBytes)
		token := hex.EncodeToString(tokenBytes)

		id := auth.NewUUIDv7()
		now := clock.Now()

		sendCount := 0
		var windowStart interface{}
		if req.Method == "email" {
			sendCount = 1
			windowStart = now
		}

		_, err = db.Exec(
			`INSERT INTO claim_requests (id, node_id, user_id, method, evidence, verification_token, email, email_token_expires_at, email_send_count, email_window_start, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, nodeID, user.ID, req.Method, req.Evidence, token, claimEmail, emailExpiry, sendCount, windowStart, now, now,
		)
		if err != nil {
			// The partial unique index catches a concurrent duplicate.
			if strings.Contains(err.Error(), "UNIQUE") {
				http.Error(w, `{"error":"you already have an open claim for this patch"}`, http.StatusConflict)
				return
			}
			http.Error(w, `{"error":"failed to create claim"}`, http.StatusInternalServerError)
			return
		}

		// The metadata/ip arguments were swapped here (the IP landed in the
		// metadata column and the payload landed in the ip column) — the
		// same class of bug node.submit had. LogAuditEventJSON's typed
		// signature makes that swap impossible to reproduce, so this fixes
		// it in passing.
		auth.LogAuditEventJSON(db, user.ID, "node.claim_requested", "node", nodeID, map[string]any{"method": req.Method}, r.RemoteAddr)

		notify(notifications.Event{
			Type:     notifications.AdminClaimRequest,
			NodeID:   nodeID,
			NodeSlug: slug,
			NodeName: nodeName,
			ActorID:  user.ID,
			EntityID: id,
			Title:    "New claim request for: " + nodeName,
			Link:     "/admin/review/claims",
		})

		if req.Method == "email" {
			sendClaimEmail(cfg, claimEmail, nodeName, token)
		}

		resp := map[string]interface{}{
			"id":     id,
			"method": req.Method,
			"status": "pending",
		}
		claimInstructions(req.Method, token, verificationDomain, claimEmail, resp)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(resp)
	}
}

// MyClaim handles GET /api/v1/nodes/{slug}/claims/mine.
// Returns the caller's open claim on this patch (with its verification
// instructions) plus which methods the patch currently supports — everything
// the claim page needs to survive a reload.
func MyClaim(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		var nodeID, nodeStatus, verificationDomain string
		err := db.QueryRow(
			"SELECT id, status, COALESCE(verification_domain,'') FROM nodes WHERE slug = ? AND removed_at IS NULL", slug,
		).Scan(&nodeID, &nodeStatus, &verificationDomain)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// A reload must never show a stale approved claim as still actionable.
		expirePastDueApprovedClaims(db, nodeID)

		resp := map[string]interface{}{
			"claim":               nil,
			"methods":             claimMethodsFor(verificationDomain, cfg),
			"verification_domain": verificationDomain,
			"node_status":         nodeStatus,
		}

		var c model.ClaimRequest
		var setupExpiresAt sql.NullString
		err = db.QueryRow(
			`SELECT id, method, evidence, status, verification_token, COALESCE(email,''), created_at, setup_expires_at
			 FROM claim_requests WHERE node_id = ? AND user_id = ? AND status IN ('pending','approved')
			 ORDER BY created_at DESC LIMIT 1`, nodeID, user.ID,
		).Scan(&c.ID, &c.Method, &c.Evidence, &c.Status, &c.VerificationToken, &c.Email, &c.CreatedAt, &setupExpiresAt)
		if err == nil {
			claim := map[string]interface{}{
				"id":         c.ID,
				"method":     c.Method,
				"evidence":   c.Evidence,
				"status":     c.Status,
				"email":      c.Email,
				"created_at": c.CreatedAt,
			}
			if setupExpiresAt.Valid {
				claim["setup_expires_at"] = setupExpiresAt.String
			}
			claimInstructions(c.Method, c.VerificationToken, verificationDomain, c.Email, claim)
			resp["claim"] = claim
		} else if err != sql.ErrNoRows {
			http.Error(w, `{"error":"failed to load claim"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

// MyClaims handles GET /api/v1/users/me/claims — every open claim the
// caller holds, across patches. My Patches is built from memberships, and an
// approved claimant holds none until setup activates the patch
// (activateClaimedNode), so a claim waiting on its claimant had no standing
// surface anywhere: the approval notification was push-only, and missing it
// left the setup window closing in silence. This is the caller reading their
// own claims, so it is not the "awaiting setup" badge docs/adr/039 forbids —
// that rule is about what *visitors* see on the patch, which still reads
// unclaimed to everyone including this person.
//
// Scoped like the expiry reminder (notifications/reminders.go): only claims
// on a patch that is still unclaimed and present, because a claim on a patch
// somebody else already activated is not something the claimant can act on.
func MyClaims(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())

		// Honest at the moment something reads it — a lapsed approval must
		// never be listed as a right still held.
		expireAllPastDueApprovedClaims(db)

		rows, err := db.Query(
			`SELECT cr.id, cr.method, cr.status, cr.created_at, cr.setup_expires_at, n.slug, n.name
			 FROM claim_requests cr
			 JOIN nodes n ON n.id = cr.node_id AND n.status = 'unclaimed' AND n.removed_at IS NULL
			 WHERE cr.user_id = ? AND cr.status IN ('pending','approved')
			 ORDER BY cr.created_at DESC`, user.ID,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to load claims"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		items := []map[string]interface{}{}
		for rows.Next() {
			var id, method, status, createdAt, slug, name string
			var setupExpiresAt sql.NullString
			if err := rows.Scan(&id, &method, &status, &createdAt, &setupExpiresAt, &slug, &name); err != nil {
				continue
			}
			item := map[string]interface{}{
				"id":         id,
				"method":     method,
				"status":     status,
				"created_at": createdAt,
				"node_slug":  slug,
				"node_name":  name,
			}
			if setupExpiresAt.Valid && setupExpiresAt.String != "" {
				item["setup_expires_at"] = setupExpiresAt.String
			}
			items = append(items, item)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"items": items})
	}
}

// WithdrawClaim handles POST /api/v1/claims/{id}/withdraw.
// A claimant rescinds their own pending claim. Distinct from rejection:
// nobody reviewed anything (docs/adr/030).
func WithdrawClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		var claimUserID, claimStatus, nodeID string
		err := db.QueryRow(
			"SELECT user_id, status, node_id FROM claim_requests WHERE id = ?", claimID,
		).Scan(&claimUserID, &claimStatus, &nodeID)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}
		if claimUserID != user.ID {
			http.Error(w, `{"error":"not your claim"}`, http.StatusForbidden)
			return
		}
		if claimStatus != "pending" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("claim is already %s", claimStatus))
			return
		}

		now := clock.Now()
		res, err := db.Exec("UPDATE claim_requests SET status = 'withdrawn', updated_at = ? WHERE id = ? AND status = 'pending'", now, claimID)
		if err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
			return
		}
		auth.LogAuditEvent(db, user.ID, "node.claim_withdrawn", "node", nodeID, r.RemoteAddr, "")

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "withdrawn"})
	}
}

// ResendClaimEmail handles POST /api/v1/claims/{id}/resend-email.
// Re-sends the verification link with a fresh 24h expiry, limited to 3 sends
// per rolling 24h window per claim.
func ResendClaimEmail(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		var claim struct {
			userID, status, method, token, email, nodeName string
			sendCount                                      int
			windowStart                                    sql.NullString
		}
		err := db.QueryRow(
			`SELECT cr.user_id, cr.status, cr.method, cr.verification_token, COALESCE(cr.email,''), cr.email_send_count, cr.email_window_start, n.name
			 FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id
			 WHERE cr.id = ?`, claimID,
		).Scan(&claim.userID, &claim.status, &claim.method, &claim.token, &claim.email, &claim.sendCount, &claim.windowStart, &claim.nodeName)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}
		if claim.userID != user.ID {
			http.Error(w, `{"error":"not your claim"}`, http.StatusForbidden)
			return
		}
		if claim.status != "pending" || claim.method != "email" {
			http.Error(w, `{"error":"this claim has no email verification to resend"}`, http.StatusBadRequest)
			return
		}

		now := time.Now().UTC()
		sendCount := claim.sendCount
		if claim.windowStart.Valid {
			if ws, err := clock.Parse(claim.windowStart.String); err != nil || now.Sub(ws) >= claimEmailSendWindow {
				sendCount = 0
			}
		} else {
			sendCount = 0
		}
		if sendCount >= claimEmailSendLimit {
			http.Error(w, `{"error":"resend limit reached"}`, http.StatusTooManyRequests)
			return
		}

		nowStr := clock.Format(now)
		expiry := clock.Format(now.Add(claimEmailTokenTTL))
		cutoff := clock.Format(now.Add(-claimEmailSendWindow))
		res, err := db.Exec(
			`UPDATE claim_requests
			 SET email_token_expires_at = ?,
			     email_send_count = CASE WHEN email_window_start IS NULL OR email_window_start <= ? THEN 1 ELSE email_send_count + 1 END,
			     email_window_start = CASE WHEN email_window_start IS NULL OR email_window_start <= ? THEN ? ELSE email_window_start END,
			     updated_at = ?
			 WHERE id = ? AND status = 'pending' AND method = 'email'
			   AND (email_window_start IS NULL OR email_window_start <= ? OR email_send_count < ?)`,
			expiry, cutoff, cutoff, nowStr, nowStr, claimID, cutoff, claimEmailSendLimit,
		)
		if err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			var curStatus string
			if db.QueryRow("SELECT status FROM claim_requests WHERE id = ?", claimID).Scan(&curStatus) == nil && curStatus != "pending" {
				http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
				return
			}
			http.Error(w, `{"error":"resend limit reached"}`, http.StatusTooManyRequests)
			return
		}

		sendClaimEmail(cfg, claim.email, claim.nodeName, claim.token)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "sent"})
	}
}

// lookupEmailClaim finds a pending email claim by its token.
func lookupEmailClaim(db *database.DB, token string) (claimID, nodeID, userID, nodeName, slug, expiresAt string, ok bool) {
	if token == "" {
		return "", "", "", "", "", "", false
	}
	err := db.QueryRow(
		`SELECT cr.id, cr.node_id, cr.user_id, n.name, n.slug, COALESCE(cr.email_token_expires_at,'')
		 FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id
		 WHERE cr.verification_token = ? AND cr.method = 'email' AND cr.status = 'pending'`, token,
	).Scan(&claimID, &nodeID, &userID, &nodeName, &slug, &expiresAt)
	return claimID, nodeID, userID, nodeName, slug, expiresAt, err == nil
}

func emailClaimExpired(expiresAt string) bool {
	exp, err := clock.Parse(expiresAt)
	return err != nil || time.Now().UTC().After(exp)
}

// EmailClaimInfo handles GET /api/v1/claims/verify-email?token=...
// The SPA link page uses this to show what's being confirmed. Read-only —
// mail scanners prefetch GETs, so nothing may change here.
func EmailClaimInfo(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _, _, nodeName, slug, expiresAt, ok := lookupEmailClaim(db, r.URL.Query().Get("token"))
		if !ok {
			http.Error(w, `{"error":"invalid or already-used verification link"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"node_name": nodeName,
			"slug":      slug,
			"expired":   emailClaimExpired(expiresAt),
		})
	}
}

// CompleteEmailClaim handles POST /api/v1/claims/verify-email with {token}.
// Possessing the link is the proof: no login required, and ownership
// transfers to the claimant's account regardless of who clicks.
func CompleteEmailClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		claimID, _, userID, _, slug, expiresAt, ok := lookupEmailClaim(db, req.Token)
		if !ok {
			http.Error(w, `{"error":"invalid or already-used verification link"}`, http.StatusNotFound)
			return
		}
		if emailClaimExpired(expiresAt) {
			http.Error(w, `{"error":"this verification link has expired. Request a new email from the claim page"}`, http.StatusBadRequest)
			return
		}

		if err := approveClaim(db, claimID, userID, r.RemoteAddr); err != nil {
			if errors.Is(err, errClaimNotPending) {
				http.Error(w, `{"error":"invalid or already-used verification link"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to approve claim"}`, http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":         "approved",
			"slug":           slug,
			"setup_required": true,
		})
	}
}

// VerifyClaim handles POST /api/v1/claims/{id}/verify — the "check now"
// button for dns and meta_tag. Both prove control of the verification
// domain, never of the cosmetic website field.
func VerifyClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		var claim model.ClaimRequest
		var nodeSlug, verificationDomain string
		err := db.QueryRow(
			`SELECT cr.id, cr.node_id, cr.user_id, cr.method, cr.verification_token, cr.status, n.slug, COALESCE(n.verification_domain,'')
			 FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id
			 WHERE cr.id = ?`, claimID,
		).Scan(&claim.ID, &claim.NodeID, &claim.UserID, &claim.Method, &claim.VerificationToken, &claim.Status, &nodeSlug, &verificationDomain)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}

		if claim.UserID != user.ID {
			http.Error(w, `{"error":"not your claim"}`, http.StatusForbidden)
			return
		}
		if claim.Status != "pending" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("claim is already %s", claim.Status))
			return
		}

		verified := false
		var verifyError string
		var verifiedDID string

		switch claim.Method {
		case "dns":
			if verificationDomain == "" {
				verifyError = "this patch no longer has a verified domain"
				break
			}
			records, err := ClaimLookupTXT(verificationDomain)
			if err != nil {
				verifyError = "DNS lookup failed — make sure the TXT record is published"
				break
			}
			target := "patchwork-verify=" + claim.VerificationToken
			for _, rec := range records {
				if strings.TrimSpace(rec) == target {
					verified = true
					break
				}
			}
			if !verified {
				verifyError = "TXT record not found — it may take a few minutes to propagate"
			}

		case "meta_tag":
			if verificationDomain == "" {
				verifyError = "this patch no longer has a verified domain"
				break
			}
			body, err := fetchClaimPage(verificationDomain)
			if err != nil {
				verifyError = "could not fetch https://" + verificationDomain
				break
			}
			if hasVerificationMetaTag(body, claim.VerificationToken) {
				verified = true
			} else {
				verifyError = "verification tag not found on the site"
			}

		// docs/adr/062. Unlike the three above, this proves a binding rather
		// than possession of a token we issued: the handle must name the DID
		// and the DID document must name the handle back. Either direction
		// alone is forgeable.
		case "did":
			if verificationDomain == "" {
				verifyError = "this patch no longer has a verified domain"
				break
			}
			did, err := claimResolver().Verify(verificationDomain)
			switch {
			case errors.Is(err, atproto.ErrNotDIDWeb):
				// Named explicitly. "Verification failed" would send someone
				// hunting a DNS typo that isn't there.
				verifyError = "that handle resolves to a DID this instance does not accept — only did:web is, because it is served from your own domain"
			case err != nil:
				verifyError = "could not verify the handle: " + err.Error()
			default:
				verifiedDID = did
				verified = true
			}

		case "admin":
			verifyError = "admin claims are reviewed manually — you'll be notified"

		case "email":
			verifyError = "check your inbox — email claims are completed via the emailed link"
		}

		if verified {
			if err := approveClaim(db, claimID, user.ID, r.RemoteAddr); err != nil {
				if errors.Is(err, errClaimNotPending) {
					http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
					return
				}
				http.Error(w, `{"error":"failed to approve claim"}`, http.StatusInternalServerError)
				return
			}
			// Recorded only on the path that proved it (docs/adr/062). A
			// failure here must not un-approve a claim that verified, so it
			// is logged rather than surfaced.
			if verifiedDID != "" {
				if _, err := db.Exec(`UPDATE nodes SET did = ? WHERE id = ?`, verifiedDID, claim.NodeID); err != nil {
					log.Printf("claims: verified %s for node %s but could not store it: %v", verifiedDID, claim.NodeID, err)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status":         "approved",
				"verified":       true,
				"slug":           nodeSlug,
				"setup_required": true,
			})
		} else {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status":   "pending",
				"verified": false,
				"error":    verifyError,
			})
		}
	}
}

// fetchClaimPage fetches https://<verificationDomain> for meta_tag
// verification, requiring HTTP 200 and restricting redirects to HTTPS on the
// same verification domain (or its www. host). Reads at most 256KB.
func fetchClaimPage(verificationDomain string) (string, error) {
	wantHost := strings.ToLower(verificationDomain)
	origCheckRedirect := ClaimHTTPClient.CheckRedirect
	client := *ClaimHTTPClient
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if origCheckRedirect != nil {
			if err := origCheckRedirect(req, via); err != nil {
				return err
			}
		} else if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		if !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("refusing non-https redirect")
		}
		host := strings.ToLower(req.URL.Hostname())
		if host != wantHost && host != "www."+wantHost {
			return fmt.Errorf("refusing cross-domain redirect to %q", host)
		}
		return nil
	}

	resp, err := client.Get("https://" + verificationDomain)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// hasVerificationMetaTag parses htmlBody as HTML5 and reports whether <head>
// contains a direct <meta name="patchwork-verify" content="<token>"> element.
func hasVerificationMetaTag(htmlBody, token string) bool {
	if token == "" {
		return false
	}
	doc, err := html.Parse(strings.NewReader(htmlBody))
	if err != nil {
		return false
	}
	head := findHeadNode(doc)
	if head == nil {
		return false
	}
	for c := head.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data != "meta" {
			continue
		}
		var name, content string
		for _, a := range c.Attr {
			switch strings.ToLower(a.Key) {
			case "name":
				name = a.Val
			case "content":
				content = a.Val
			}
		}
		if strings.EqualFold(strings.TrimSpace(name), "patchwork-verify") && content == token {
			return true
		}
	}
	return false
}

func findHeadNode(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && n.Data == "head" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "body" {
			continue
		}
		if found := findHeadNode(c); found != nil {
			return found
		}
	}
	return nil
}

// ListClaims handles GET /api/v1/admin/claims. Filtered by ?status, which
// defaults to the review queue. The panel also asks for 'approved' — the
// claims that cleared review and are waiting on their claimant to finish
// setup (docs/adr/039) — because approving used to drop a claim out of every
// admin surface at once, leaving the approval visible only in a toast.
func ListClaims(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status := r.URL.Query().Get("status")
		if status == "" {
			status = "pending"
		}
		// A listed approval is a claim to be waited on, so it has to be one
		// that is actually still live.
		if status == "approved" {
			expireAllPastDueApprovedClaims(db)
		}
		after, limit := parsePaginationParams(r)

		query := `SELECT cr.id, cr.node_id, cr.user_id, cr.method, cr.evidence, cr.status, cr.created_at, COALESCE(cr.email,''),
			COALESCE(cr.setup_expires_at,''), n.name, n.slug, COALESCE(n.verification_domain,''), ` + usernameExpr("u") + `, ` + displayNameExpr("u") + `
			FROM claim_requests cr
			JOIN nodes n ON cr.node_id = n.id
			JOIN users u ON cr.user_id = u.id
			WHERE cr.status = ?`
		args := []interface{}{status}
		if status == "approved" {
			// Cleared review is not the same as still awaiting setup: the
			// claim row keeps saying 'approved' once the claimant has built
			// the patch, and only the node records that they did. Without
			// this the section asks admins to keep waiting on patches that
			// are already live — a claimed venue sat in the queue that way
			// on a running instance.
			query += " AND n.status = 'unclaimed' AND n.removed_at IS NULL"
		}
		// One patch's claims, for the patch's own verification settings,
		// which used to read the instance's first page of the queue and
		// count the rows that were theirs: a claim on page two was "No open
		// claims".
		if nodeID := r.URL.Query().Get("node_id"); nodeID != "" {
			query += " AND cr.node_id = ?"
			args = append(args, nodeID)
		}

		if sortKey, id, ok := decodeCursor(after); after != "" && ok {
			query += " AND " + keysetCondition("cr.created_at", "cr.id", true)
			args = append(args, sortKey, sortKey, id)
		}
		query += " ORDER BY cr.created_at DESC, cr.id DESC LIMIT ?"
		args = append(args, limit+1)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, `{"error":"failed to query claims"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type claimItem struct {
			ID                 string `json:"id"`
			NodeID             string `json:"node_id"`
			UserID             string `json:"user_id"`
			Method             string `json:"method"`
			Evidence           string `json:"evidence"`
			Status             string `json:"status"`
			CreatedAt          string `json:"created_at"`
			Email              string `json:"email"`
			SetupExpiresAt     string `json:"setup_expires_at,omitempty"`
			NodeName           string `json:"node_name"`
			NodeSlug           string `json:"node_slug"`
			VerificationDomain string `json:"verification_domain"`
			ClaimantName       string `json:"claimant_username"`
			ClaimantDisplay    string `json:"claimant_display_name"`
		}

		var items []claimItem
		for rows.Next() {
			var c claimItem
			if err := rows.Scan(&c.ID, &c.NodeID, &c.UserID, &c.Method, &c.Evidence, &c.Status, &c.CreatedAt, &c.Email,
				&c.SetupExpiresAt, &c.NodeName, &c.NodeSlug, &c.VerificationDomain, &c.ClaimantName, &c.ClaimantDisplay); err != nil {
				continue
			}
			items = append(items, c)
		}

		hasMore := len(items) > limit
		if hasMore {
			items = items[:limit]
		}
		if items == nil {
			items = []claimItem{}
		}

		resp := map[string]interface{}{"items": items}
		if hasMore && len(items) > 0 {
			last := items[len(items)-1]
			resp["next_cursor"] = encodeCursor(last.CreatedAt, last.ID)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

// ReviewClaim handles PATCH /api/v1/admin/claims/{id}.
func ReviewClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		var req struct {
			Action string `json:"action"` // "approve" or "reject"
			Note   string `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		var claim model.ClaimRequest
		err := db.QueryRow(
			"SELECT id, node_id, user_id, status FROM claim_requests WHERE id = ?", claimID,
		).Scan(&claim.ID, &claim.NodeID, &claim.UserID, &claim.Status)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}
		if claim.Status != "pending" {
			http.Error(w, `{"error":"claim is not pending"}`, http.StatusBadRequest)
			return
		}

		now := clock.Now()
		resp := map[string]interface{}{"status": "ok"}

		switch req.Action {
		case "approve":
			if err := approveClaimWithReview(db, claimID, admin.ID, req.Note, r.RemoteAddr); err != nil {
				if errors.Is(err, errClaimNotPending) {
					http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
					return
				}
				http.Error(w, `{"error":"failed to approve claim"}`, http.StatusInternalServerError)
				return
			}
			resp["setup_required"] = true

		case "reject":
			res, err := db.Exec("UPDATE claim_requests SET status = 'rejected', reviewed_by = ?, review_note = ?, updated_at = ? WHERE id = ? AND status = 'pending'",
				admin.ID, req.Note, now, claimID)
			if err != nil {
				http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
				return
			}
			if n, _ := res.RowsAffected(); n != 1 {
				http.Error(w, `{"error":"claim is not pending"}`, http.StatusConflict)
				return
			}
			auth.LogAuditEvent(db, admin.ID, "node.claim_rejected", "node", claim.NodeID, r.RemoteAddr, "")

		default:
			http.Error(w, `{"error":"action must be 'approve' or 'reject'"}`, http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

// AdminSetVerificationDomain handles PATCH /api/v1/admin/nodes/{slug}/verification-domain.
// Instance admins set or clear the trust anchor for an unclaimed patch.
func AdminSetVerificationDomain(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		var req struct {
			Domain string `json:"domain"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		domain, err := validateExplicitDomain(req.Domain)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}

		var nodeID, nodeStatus string
		if err := db.QueryRow("SELECT id, status FROM nodes WHERE slug = ? AND removed_at IS NULL", slug).Scan(&nodeID, &nodeStatus); err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if nodeStatus != "unclaimed" {
			http.Error(w, `{"error":"verification domains only apply to unclaimed patches"}`, http.StatusBadRequest)
			return
		}

		now := clock.Now()
		res, err := db.Exec("UPDATE nodes SET verification_domain = ?, updated_at = ? WHERE id = ? AND status = 'unclaimed' AND removed_at IS NULL", domain, now, nodeID)
		if err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			http.Error(w, `{"error":"verification domains only apply to unclaimed patches"}`, http.StatusBadRequest)
			return
		}
		// Metadata/ip were swapped here; see the note on node.claim_requested above.
		auth.LogAuditEventJSON(db, admin.ID, "node.verification_domain_set", "node", nodeID, map[string]any{"domain": domain}, r.RemoteAddr)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "ok", "verification_domain": domain})
	}
}

// AdminAssignOwner handles POST /api/v1/admin/nodes/{slug}/assign.
// An admin directly names who setup is reserved for — consent still can't
// be assigned, so this opens the same 14-day setup window a self-service
// claim would (docs/adr/039), it just skips proof.
func AdminAssignOwner(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		var req struct {
			UserID string `json:"user_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UserID == "" {
			http.Error(w, `{"error":"user_id is required"}`, http.StatusBadRequest)
			return
		}

		// Verify node is unclaimed.
		var nodeID, nodeStatus, nodeName string
		err := db.QueryRow("SELECT id, status, name FROM nodes WHERE slug = ? AND removed_at IS NULL", slug).Scan(&nodeID, &nodeStatus, &nodeName)
		if err != nil {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if nodeStatus != "unclaimed" {
			http.Error(w, `{"error":"patch is not unclaimed"}`, http.StatusBadRequest)
			return
		}

		// Verify target user exists.
		var userExists int
		db.QueryRow("SELECT COUNT(*) FROM users WHERE id = ?", req.UserID).Scan(&userExists)
		if userExists == 0 {
			http.Error(w, `{"error":"user not found"}`, http.StatusNotFound)
			return
		}

		claimID := auth.NewUUIDv7()
		now := time.Now().UTC()
		nowStr := clock.Format(now)
		expiresAt := clock.Format(now.Add(setupWindow))
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to assign owner"}`, http.StatusInternalServerError)
			return
		}
		defer tx.Rollback()

		_, err = tx.Exec(
			// verification_token is unused for the admin method but given an
			// empty string rather than left NULL: model.ClaimRequest scans it
			// into a plain string everywhere claims are read back.
			`INSERT INTO claim_requests (id, node_id, user_id, method, evidence, status, verification_token, setup_expires_at, created_at, updated_at)
			 VALUES (?, ?, ?, 'admin', 'Assigned by instance admin', 'approved', '', ?, ?, ?)`,
			claimID, nodeID, req.UserID, expiresAt, nowStr, nowStr,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to assign owner"}`, http.StatusInternalServerError)
			return
		}
		if err := rejectSiblingPendingClaims(tx, claimID, nodeID, nowStr); err != nil {
			http.Error(w, `{"error":"failed to assign owner"}`, http.StatusInternalServerError)
			return
		}
		if err := tx.Commit(); err != nil {
			http.Error(w, `{"error":"failed to assign owner"}`, http.StatusInternalServerError)
			return
		}
		notifyClaimApproved(claimID, nodeID, slug, nodeName, req.UserID, expiresAt)

		// Metadata/ip were swapped here; see the note on node.claim_requested above.
		auth.LogAuditEventJSON(db, admin.ID, "node.owner_assigned", "node", nodeID, map[string]any{"assigned_to": req.UserID}, r.RemoteAddr)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "slug": slug, "setup_required": true})
	}
}

// errClaimNotPending reports that a pending-to-terminal claim transition lost
// the race: the claim was already approved, rejected, or withdrawn.
var errClaimNotPending = errors.New("claim is not pending")

// rejectSiblingPendingClaims marks all other pending claims on nodeID rejected
// inside the caller's transaction.
func rejectSiblingPendingClaims(tx *sql.Tx, claimID, nodeID, now string) error {
	_, err := tx.Exec(
		"UPDATE claim_requests SET status = 'rejected', review_note = 'Another claim was approved', updated_at = ? WHERE node_id = ? AND status = 'pending' AND id != ?",
		now, nodeID, claimID,
	)
	return err
}

// notifyClaimApproved notifies the claimant that setup is open (docs/adr/039).
func notifyClaimApproved(claimID, nodeID, nodeSlug, nodeName, claimantID, expiresAt string) {
	notify(notifications.Event{
		Type:     notifications.ClaimApproved,
		NodeID:   nodeID,
		NodeSlug: nodeSlug,
		NodeName: nodeName,
		TargetID: claimantID,
		EntityID: claimID,
		Title:    "Your claim on " + nodeName + " was approved",
		Body:     "Finish setting up the patch to make it yours. This approval expires " + formatClaimDate(expiresAt) + ".",
		Link:     weblink.PatchSetup(nodeSlug),
	})
}

// formatClaimDate renders an ISO timestamp for claimant-facing copy
// ("expires August 7, 2026"). Falls back to the raw string if parsing ever
// fails — never worth failing a notification over.
func formatClaimDate(iso string) string {
	t, err := clock.Parse(iso)
	if err != nil {
		return iso
	}
	return t.Format("January 2, 2006")
}

// markClaimApproved transitions a pending claim to 'approved', opens its
// 14-day setup window, and rejects competing pending claims atomically in a
// transaction (docs/adr/039). It never touches the nodes row — approval is no
// longer activation.
func markClaimApproved(db *database.DB, claimID, reviewedBy, reviewNote string) (nodeID string, err error) {
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var nodeSlug, nodeName, claimantID string
	err = tx.QueryRow(
		`SELECT cr.node_id, n.slug, n.name, cr.user_id FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id WHERE cr.id = ?`,
		claimID,
	).Scan(&nodeID, &nodeSlug, &nodeName, &claimantID)
	if err != nil {
		return "", err
	}

	now := time.Now().UTC()
	nowStr := clock.Format(now)
	expiresAt := clock.Format(now.Add(setupWindow))
	var res sql.Result
	if reviewedBy != "" {
		res, err = tx.Exec(
			"UPDATE claim_requests SET status = 'approved', setup_expires_at = ?, reviewed_by = ?, review_note = ?, updated_at = ? WHERE id = ? AND status = 'pending'",
			expiresAt, reviewedBy, reviewNote, nowStr, claimID,
		)
	} else {
		res, err = tx.Exec(
			"UPDATE claim_requests SET status = 'approved', setup_expires_at = ?, updated_at = ? WHERE id = ? AND status = 'pending'",
			expiresAt, nowStr, claimID,
		)
	}
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", errClaimNotPending
	}
	if err := rejectSiblingPendingClaims(tx, claimID, nodeID, nowStr); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}

	notifyClaimApproved(claimID, nodeID, nodeSlug, nodeName, claimantID, expiresAt)
	return nodeID, nil
}

// approveClaim marks a claim approved (docs/adr/039) and logs the audit
// event under actorID — the claimant for self-service verification.
func approveClaim(db *database.DB, claimID, actorID, remoteAddr string) error {
	nodeID, err := markClaimApproved(db, claimID, "", "")
	if err != nil {
		return err
	}
	auth.LogAuditEvent(db, actorID, "node.claim_approved", "node", nodeID, remoteAddr, "")
	return nil
}

// approveClaimWithReview marks a claim approved with admin review metadata
// atomically in one transaction and logs the audit event.
func approveClaimWithReview(db *database.DB, claimID, adminID, note, remoteAddr string) error {
	nodeID, err := markClaimApproved(db, claimID, adminID, note)
	if err != nil {
		return err
	}
	auth.LogAuditEvent(db, adminID, "node.claim_approved", "node", nodeID, remoteAddr, "")
	return nil
}

// errNodeNotUnclaimed reports that activation lost the race: the node
// stopped being unclaimed between the handler's check and the update.
var errNodeNotUnclaimed = fmt.Errorf("node is not unclaimed")

// activateClaimedNode is the activation core of patch setup (docs/adr/039):
// flips an unclaimed patch to active under its new owner and grants them
// admin membership. Used only by SetupClaim — approval no longer touches
// the nodes row, so this is the one place a node actually goes live.
func activateClaimedNode(db *database.DB, nodeID, newOwnerID, now string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Conditional on still-unclaimed so two racing setups can't both
	// activate: the status check in SetupClaim is advisory, this is the gate.
	res, err := tx.Exec(
		// Submitting setup is the moment the patch becomes active and its
		// community arrives, so it is the moment it joined the quilt
		// (docs/adr/076). updated_at cannot carry this: every later edit
		// moves it.
		"UPDATE nodes SET owner_id = ?, status = 'active', activated_at = ?, updated_at = ? WHERE id = ? AND status = 'unclaimed'",
		newOwnerID, now, now, nodeID,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNodeNotUnclaimed
	}

	// Create admin membership for new owner (if not already a member). A
	// failure here must fail setup: otherwise the patch goes active with an
	// owner who holds no admin membership.
	var existingMem int
	if err := tx.QueryRow("SELECT COUNT(*) FROM memberships WHERE user_id = ? AND node_id = ?", newOwnerID, nodeID).Scan(&existingMem); err != nil {
		return fmt.Errorf("check existing membership: %w", err)
	}
	if existingMem == 0 {
		memID := auth.NewUUIDv7()
		_, err = tx.Exec(
			"INSERT INTO memberships (id, user_id, node_id, role, status, joined_at) VALUES (?, ?, ?, 'admin', 'active', ?)",
			memID, newOwnerID, nodeID, now,
		)
	} else {
		_, err = tx.Exec("UPDATE memberships SET role = 'admin', status = 'active', "+roleSinceNow+" WHERE user_id = ? AND node_id = ?", newOwnerID, nodeID)
	}
	if err != nil {
		return fmt.Errorf("grant admin membership: %w", err)
	}

	// The per-patch trusted-contributor grant ends here
	// (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-
	// calendar.md, decision 2). It was standing on a calendar nobody owned;
	// the calendar now has an owner, and review is owed to whoever owns it
	// (docs/adr/026). ADR 026 already says trusted contributors "become
	// ordinary suggesters there" on claim — for the quilt-wide flag that is
	// what the `status == 'unclaimed'` condition in every gate does, and for
	// a per-patch row it is this delete, because the row would otherwise
	// outlive the condition it was granted under.
	//
	// The patch also drops off any trust request that named it: an ask to
	// keep this listing's calendar is answered by the claim, not by an
	// admin, and a request left with nothing resolves itself as moot.
	if _, err := tx.Exec(`DELETE FROM node_trusted_contributors WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("clear per-patch trust: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM trust_request_nodes WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("clear trust requests for node: %w", err)
	}
	return tx.Commit()
}

// SetupClaim handles POST /api/v1/claims/{id}/setup — the creation moment
// (docs/adr/039). An approved claim is a single-use, expiring right to enter
// the patch creation flow prepopulated with the listing's data: this
// activates the node, grants the claimant admin, and adopts the
// then-current lining out loud, exactly as at ordinary patch creation.
func SetupClaim(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		claimID := r.PathValue("id")

		// The setup form reuses the creation form, template picker included —
		// setup allows everything creation allows (docs/adr/039). The body is
		// optional; an empty one keeps the default template, same as before.
		var req struct {
			Template         string `json:"template"`
			MembershipPolicy string `json:"membership_policy"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if req.MembershipPolicy != "" && !oneOf(req.MembershipPolicy, membershipPolicies) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("membership_policy must be one of %s",
				strings.Join(membershipPolicies, ", ")))
			return
		}
		if req.Template != "" {
			valid := false
			for _, t := range governance.ValidTemplates {
				if t == req.Template {
					valid = true
					break
				}
			}
			if !valid {
				http.Error(w, `{"error":"unknown governance template"}`, http.StatusBadRequest)
				return
			}
		}

		var claimUserID, claimStatus, nodeID, nodeSlug, nodeStatus string
		var setupExpiresAt sql.NullString
		err := db.QueryRow(
			`SELECT cr.user_id, cr.status, cr.setup_expires_at, n.id, n.slug, n.status
			 FROM claim_requests cr JOIN nodes n ON cr.node_id = n.id
			 WHERE cr.id = ?`, claimID,
		).Scan(&claimUserID, &claimStatus, &setupExpiresAt, &nodeID, &nodeSlug, &nodeStatus)
		if err != nil {
			http.Error(w, `{"error":"claim not found"}`, http.StatusNotFound)
			return
		}
		if claimUserID != user.ID {
			http.Error(w, `{"error":"not your claim"}`, http.StatusForbidden)
			return
		}
		if claimStatus != "approved" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("claim is %s, not approved", claimStatus))
			return
		}

		now := time.Now().UTC()
		nowStr := clock.Format(now)
		if setupExpiresAt.Valid && setupExpiresAt.String != "" {
			if exp, perr := clock.Parse(setupExpiresAt.String); perr == nil && now.After(exp) {
				db.Exec("UPDATE claim_requests SET status = 'expired', updated_at = ? WHERE id = ?", nowStr, claimID)
				http.Error(w, `{"error":"this claim's setup window has expired. The patch is claimable again"}`, http.StatusGone)
				return
			}
		}
		// No "awaiting setup" state exists — a claim that hasn't finished
		// setup leaves the patch unclaimed to everyone (docs/adr/039). If it
		// isn't unclaimed anymore, either this claim already consumed the
		// window or someone else's did.
		if nodeStatus != "unclaimed" {
			http.Error(w, `{"error":"this patch is no longer unclaimed"}`, http.StatusConflict)
			return
		}

		if err := activateClaimedNode(db, nodeID, user.ID, nowStr); err != nil {
			if err == errNodeNotUnclaimed {
				http.Error(w, `{"error":"this patch is no longer unclaimed"}`, http.StatusConflict)
				return
			}
			http.Error(w, `{"error":"failed to complete setup"}`, http.StatusInternalServerError)
			return
		}

		// Who can join, settled here rather than inherited. A listing carries
		// a membership policy nobody picked — it is written at submission and
		// means nothing while unclaimed, because an unclaimed patch takes
		// followers only (memberships.go). The moment this claim activates it,
		// that unchosen value goes live and decides the door. Creation refuses
		// to proceed without an answer to this question and setup is the same
		// moment (docs/adr/039), so it asks too; the fallback is the template's
		// own policy, never the row's, because a claimant who picked Minimal
		// asked for an invite-only patch even through a client that sends no
		// policy of its own. Written before the absorb below, which reads the
		// row back into the rules file.
		policy := req.MembershipPolicy
		if policy == "" {
			// ForkForNode's own fallback for an unnamed template, so the
			// policy and the documents come from one template.
			tmpl := req.Template
			if tmpl == "" {
				tmpl = "casual"
			}
			if tr, terr := governance.TemplateRules(tmpl); terr == nil {
				policy = tr.MembershipPolicy
			}
		}
		if policy != "" {
			if _, err := db.Exec("UPDATE nodes SET membership_policy = ? WHERE id = ?", policy, nodeID); err != nil {
				log.Printf("claims: set membership policy for node %s: %v", nodeID, err)
			}
		}

		// Governance is created here, not at claim approval — an unclaimed
		// patch carries none (docs/adr/039). Best-effort like every other
		// governance write; a missing data dir (gitless test/dev runs) is
		// tolerated, same as the startup backfill.
		forked := false
		if dataDir := governance.GetDataDir(); dataDir != "" {
			if err := governance.ForkForNode(dataDir, nodeID, req.Template); err != nil {
				log.Printf("claims: governance fork for node %s: %v", nodeID, err)
			} else {
				forked = true
			}
		}
		if forked {
			// Absorb the row's live membership settings into the template's
			// rules file, then sync the rules into the DB cache — the same
			// treatment as ordinary creation (docs/adr/041). Without the
			// absorb, the rules file holds the template's membership policy,
			// and a later amendment sync would clobber the enforced value.
			// The row now carries the policy chosen just above, so what
			// travels into the rules file is the claimant's answer.
			dataDir := governance.GetDataDir()
			var membershipPolicy, fpJSON string
			db.QueryRow(`SELECT membership_policy, COALESCE(follower_permissions,'') FROM nodes WHERE id = ?`, nodeID).
				Scan(&membershipPolicy, &fpJSON)
			if rules, err := governance.ReadRules(dataDir, nodeID); err == nil {
				if membershipPolicy != "" {
					rules.MembershipPolicy = membershipPolicy
				}
				if fpJSON != "" && fpJSON != "{}" {
					json.Unmarshal([]byte(fpJSON), &rules.FollowerPermissions)
				}
				if _, err := governance.WriteRules(dataDir, nodeID, rules, "Membership settings from claim setup"); err != nil {
					log.Printf("claims: absorb setup settings for node %s: %v", nodeID, err)
				}
			}
			if err := governance.SyncRulesToDB(db, dataDir, nodeID); err != nil {
				log.Printf("claims: sync governance rules for node %s: %v", nodeID, err)
			}
		} else {
			// Cache the rules on the row anyway — the unclaimed row carries
			// the pre-leadership column default (migration 041); gitless runs
			// get complete defaults.
			if err := governance.SyncConfigToDB(db, governance.GetDataDir(), nodeID); err != nil {
				log.Printf("claims: governance config sync for node %s: %v", nodeID, err)
			}
		}
		CreateDefaultLining(db, nodeID, user.ID)
		CreateTemplateDocs(db, nodeID, req.Template, user.ID)

		// The claim row stays 'approved' — a second setup attempt is refused
		// because the node is no longer unclaimed, not because the claim
		// changed state (docs/adr/039).
		auth.LogAuditEvent(db, user.ID, "node.claimed", "node", nodeID, r.RemoteAddr, "")
		// The person who added the listing hears that its owner came
		// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md,
		// decision 7). After activation, because setup is the moment the
		// patch went live; a setup refused above never reaches this.
		notifySubmissionClaimed(db, nodeID, user.ID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "ok", "slug": nodeSlug})
	}
}
