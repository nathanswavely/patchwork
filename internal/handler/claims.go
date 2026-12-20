package handler

// Claiming an unclaimed patch (docs/adr/030). A claim is an assertion of
// ownership pending proof, never a reservation: claims on the same patch run
// concurrently, one open claim per user per patch, first proof wins. All
// self-service verification (dns, meta_tag, email) anchors on the node's
// verification_domain — a domain vetted through admin/trusted paths — never
// on the cosmetic website field.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
	"github.com/patchwork-toolkit/patchwork/internal/mail"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/safehttp"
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
		if _, err := db.Exec("UPDATE nodes SET verification_domain = ? WHERE id = ?", deriveVerificationDomain(r.website), r.id); err != nil {
			log.Printf("claims: verification domain backfill for node %s: %v", r.id, err)
		}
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
	if _, err := db.Exec(
		`UPDATE claim_requests SET status = 'expired', updated_at = ?
		 WHERE node_id = ? AND status = 'approved' AND setup_expires_at IS NOT NULL AND setup_expires_at < ?
		   AND `+claimNodeStillUnclaimed,
		now, nodeID, now,
	); err != nil {
		log.Printf("claims: expire past-due approved claims for node %s: %v", nodeID, err)
	}
}

// expireAllPastDueApprovedClaims is the same lazy sweep across every node,
// for the two surfaces that list claims they did not arrive at through one
// patch: the admin queue's awaiting-setup section and MyClaims. Those read
// claims in bulk, so there is no single nodeID to scope to, and an approved
// row whose window has closed must not be listed as still awaiting anybody.
func expireAllPastDueApprovedClaims(db *database.DB) {
	now := clock.Now()
	if _, err := db.Exec(
		`UPDATE claim_requests SET status = 'expired', updated_at = ?
		 WHERE status = 'approved' AND setup_expires_at IS NOT NULL AND setup_expires_at < ?
		   AND `+claimNodeStillUnclaimed,
		now, now,
	); err != nil {
		log.Printf("claims: expire past-due approved claims: %v", err)
	}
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
		if err := db.QueryRow("SELECT COUNT(*) FROM claim_requests WHERE node_id = ? AND status = 'approved'", nodeID).Scan(&approvedOpen); err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
		if approvedOpen > 0 {
			http.Error(w, `{"error":"this patch has an approved claim awaiting setup"}`, http.StatusConflict)
			return
		}

		// One open claim per user per patch — other people's claims never
		// block yours (docs/adr/030).
		var mine int
		if err := db.QueryRow("SELECT COUNT(*) FROM claim_requests WHERE node_id = ? AND user_id = ? AND status = 'pending'", nodeID, user.ID).Scan(&mine); err != nil {
			http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
			return
		}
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
				 VALUES (?, ?, ?, 'email', ?, '', ?, ?, ?)`,
				id, nodeID, user.ID, introClaimEvidence, claimEmail, now, now,
			); err != nil {
				if strings.Contains(err.Error(), "UNIQUE") {
					http.Error(w, `{"error":"you already have an open claim for this patch"}`, http.StatusConflict)
					return
				}
				http.Error(w, `{"error":"failed to create claim"}`, http.StatusInternalServerError)
				return
			}
			auditClaim(db, id, user.ID, "node.claim_requested", nil, r.RemoteAddr)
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
		if facts, err := loadClaimFacts(db, id); err == nil {
			logClaimAudit(db, facts, user.ID, "node.claim_requested", nil, r.RemoteAddr)
			notify(claimStartedNotice(facts))
		}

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
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			log.Printf("request claim: writing the answer: %v", err)
		}
	}
}
