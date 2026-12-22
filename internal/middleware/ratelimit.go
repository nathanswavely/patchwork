package middleware

import (
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
)

// maxRateLimiterEntries bounds the number of keys retained in any
// RateLimiterStore so a flood of distinct IPs or usernames cannot grow memory
// without limit.
const maxRateLimiterEntries = 50000

// rateLimiterEntry holds a limiter and its last access time (UnixNano) for
// cleanup. lastSeen is atomic so concurrent HTTP goroutines and the background
// cleanup goroutine never race on it.
type rateLimiterEntry struct {
	limiter  *rate.Limiter
	lastSeen atomic.Int64
}

// RateLimiterStore manages per-key rate limiters with periodic cleanup and a
// hard size cap. limiters is a sync.Map (not a plain map behind mu) because
// Allow is called on every request across every key: the read/write mix favors
// sync.Map's lock-free reads over a mutex that every request would contend on.
type RateLimiterStore struct {
	limiters sync.Map
	count    atomic.Int64
	evictMu  sync.Mutex
	maxSize  int
	r        rate.Limit
	burst    int
}

// NewRateLimiterStore creates a store with the given rate (events/second) and burst.
func NewRateLimiterStore(r rate.Limit, burst int) *RateLimiterStore {
	s := &RateLimiterStore{
		r:       r,
		burst:   burst,
		maxSize: maxRateLimiterEntries,
	}
	go s.cleanup()
	return s
}

func (s *RateLimiterStore) getLimiter(key string) *rate.Limiter {
	now := time.Now().UnixNano()
	if val, ok := s.limiters.Load(key); ok {
		entry := val.(*rateLimiterEntry)
		entry.lastSeen.Store(now)
		return entry.limiter
	}
	entry := &rateLimiterEntry{
		limiter: rate.NewLimiter(s.r, s.burst),
	}
	entry.lastSeen.Store(now)
	actual, loaded := s.limiters.LoadOrStore(key, entry)
	if loaded {
		actual.(*rateLimiterEntry).lastSeen.Store(now)
		return actual.(*rateLimiterEntry).limiter
	}
	if s.maxSize > 0 && s.count.Add(1) > int64(s.maxSize) {
		s.evict(now)
	}
	return entry.limiter
}

func (s *RateLimiterStore) evict(now int64) {
	s.evictMu.Lock()
	defer s.evictMu.Unlock()
	if s.maxSize <= 0 || s.count.Load() <= int64(s.maxSize) {
		return
	}
	// First reclaim entries idle for more than an hour.
	s.cleanupBefore(now - int64(time.Hour))
	if s.count.Load() <= int64(s.maxSize) {
		return
	}
	// Still over cap: drop the oldest entries down to 90% of maxSize so a
	// sustained flood amortizes eviction work.
	type keyAge struct {
		key      any
		lastSeen int64
	}
	var entries []keyAge
	s.limiters.Range(func(key, value any) bool {
		entries = append(entries, keyAge{
			key:      key,
			lastSeen: value.(*rateLimiterEntry).lastSeen.Load(),
		})
		return true
	})
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].lastSeen < entries[j].lastSeen
	})
	target := s.maxSize - s.maxSize/10
	if target >= s.maxSize {
		target = s.maxSize - 1
	}
	if target < 0 {
		target = 0
	}
	for i := 0; i < len(entries) && s.count.Load() > int64(target); i++ {
		if _, loaded := s.limiters.LoadAndDelete(entries[i].key); loaded {
			s.count.Add(-1)
		}
	}
}

func (s *RateLimiterStore) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		s.cleanupBefore(time.Now().Add(-1 * time.Hour).UnixNano())
	}
}

func (s *RateLimiterStore) cleanupBefore(cutoff int64) {
	s.limiters.Range(func(key, value any) bool {
		entry := value.(*rateLimiterEntry)
		if entry.lastSeen.Load() < cutoff {
			if _, loaded := s.limiters.LoadAndDelete(key); loaded {
				s.count.Add(-1)
			}
		}
		return true
	})
}

// Allow returns true if the request for the given key is allowed.
func (s *RateLimiterStore) Allow(key string) bool {
	return s.getLimiter(key).Allow()
}

// Per-endpoint rate limiter factories.
var (
	// MagicLink: 3 per email/hour + 10 per IP/hour.
	magicLinkEmailLimiter = NewRateLimiterStore(rate.Every(20*time.Minute), 3)
	magicLinkIPLimiter    = NewRateLimiterStore(rate.Every(6*time.Minute), 10)

	// MagicCode verification: 10 attempts per email per 15 minutes — one
	// budget for the window a code is alive in. This is not what stops a
	// guesser. The row's own `attempts` counter is: it cannot be escaped by
	// changing address, network or process, and at five wrong codes it marks
	// the row used, spending the emailed link too. This limiter only keeps
	// the endpoint cheap, so a flood aimed at one mailbox does not buy an
	// unbounded number of hashes and queries.
	magicCodeEmailLimiter = NewRateLimiterStore(rate.Every(90*time.Second), 10)

	// InviteGeneration: 20 per admin/hour.
	inviteGenerationLimiter = NewRateLimiterStore(rate.Every(3*time.Minute), 20)

	// UnauthedAuth guards the unauthenticated auth endpoints (invite redeem
	// and validate, signup and validate, WebAuthn login begin and finish).
	// These are not brute-force paths — every token is crypto/rand-backed —
	// but each request converts into retained server memory, most sharply in
	// WebAuthn login begin, which stores a challenge for five minutes. The
	// budget is generous enough that a real person fumbling a passkey never
	// notices: 30 requests up front, refilling at one every two seconds.
	unauthedAuthIPLimiter = NewRateLimiterStore(rate.Every(2*time.Second), 30)

	// A coarse instance-wide ceiling, so a distributed source cannot bypass
	// the per-IP budget by spreading across addresses. 25/sec sustained with
	// a 250 burst is far above organic use of these six routes.
	unauthedAuthGlobalLimiter = NewRateLimiterStore(rate.Every(40*time.Millisecond), 250)

	// RecoveryRedeem is tighter than the other unauthed limits because
	// recovery codes carry ~59 bits, not 256: a real person mistyping a
	// code off paper gets 5 tries then one every 2 minutes per account,
	// while a guesser gets nowhere near the keyspace.
	recoveryRedeemLimiter = NewRateLimiterStore(rate.Every(2*time.Minute), 5)

	// Attestation issuance (docs/adr/087): 10 up front, refilling one a
	// minute. An admin proving the role to a host signs one nonce, maybe
	// two after a typo; nobody has an honest reason for a hundred. Modest
	// rather than tight — the route is already behind admin plus a fresh
	// passkey assertion, so this is a ceiling on RSA signing work, not a
	// second gate.
	attestationLimiter = NewRateLimiterStore(rate.Every(time.Minute), 10)
)

// The Label's message form (docs/adr/2026-12-02-the-label-takes-a-message.md)
// is open to anyone and every message rings the instance admins' bell, so it
// has a budget of its own rather than borrowing the auth one: five an hour per
// address with a burst of three, and sixty an hour across the instance so a
// spread of addresses cannot flood the queue.
var (
	labelMessageIPLimiter     = NewRateLimiterStore(rate.Every(12*time.Minute), 3)
	labelMessageGlobalLimiter = NewRateLimiterStore(rate.Every(time.Minute), 60)
)

// LabelMessageRateLimit throttles the Label's message form per client IP and
// instance-wide, signed in or not. The client IP comes from ClientIP, so a
// forged X-Forwarded-For cannot mint a fresh bucket.
func LabelMessageRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !labelMessageIPLimiter.Allow("label:" + senderBlock(ClientIP(r))) {
			tooManyRequests(w)
			return
		}
		if !labelMessageGlobalLimiter.Allow("label:global") {
			tooManyRequests(w)
			return
		}
		next(w, r)
	}
}

// senderBlock is the bucket an address is rationed in. An IPv4 address is
// its own. An IPv6 address is its /64: that is what one customer is handed,
// and every address inside it is theirs to use, so keying on the whole
// address gave one sender as many buckets as they cared to rotate through,
// and with them the instance-wide budget that keeps the form open for
// everybody else. Anything that does not parse is used as it is.
func senderBlock(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return ip
	}
	return prefix.String()
}

// CheckAttestationRate limits how often one admin can have the instance key
// sign a nonce. Keyed on the account rather than the address: the gate above
// it already established who this is, and an admin moving between networks
// should not get a fresh budget for doing so.
func CheckAttestationRate(adminID string) error {
	if !attestationLimiter.Allow("admin:" + adminID) {
		return fmt.Errorf("rate limit exceeded")
	}
	return nil
}

// CheckMagicLinkRate checks rate limits for magic link. Returns error message if limited.
// The caller's IP bucket is checked first so one abusive IP cannot drain every
// victim's per-email bucket or grow the email map unboundedly.
func CheckMagicLinkRate(email, ip string) error {
	if !magicLinkIPLimiter.Allow("ip:" + ip) {
		return fmt.Errorf("rate limit exceeded for IP")
	}
	if !magicLinkEmailLimiter.Allow("email:" + email) {
		return fmt.Errorf("rate limit exceeded for email")
	}
	return nil
}

// CheckMagicCodeRate limits verification attempts per email address. Keyed on
// the address rather than the caller, because the address is what a guesser
// would be attacking and an IP is what they would change. The refusal it
// returns is never shown to the client in a form that differs from a wrong
// code — see auth.ErrInvalidMagicCode.
func CheckMagicCodeRate(email string) error {
	if !magicCodeEmailLimiter.Allow("code:" + email) {
		return fmt.Errorf("rate limit exceeded for email")
	}
	return nil
}

// UnauthedAuthRateLimit throttles an unauthenticated auth route per client IP
// and instance-wide. The client IP comes from ClientIP, so it cannot be forged
// into a fresh bucket by way of X-Forwarded-For.
func UnauthedAuthRateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !unauthedAuthIPLimiter.Allow("auth:" + ClientIP(r)) {
			tooManyRequests(w)
			return
		}
		if !unauthedAuthGlobalLimiter.Allow("auth:global") {
			tooManyRequests(w)
			return
		}
		next(w, r)
	}
}

func tooManyRequests(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	if _, err := w.Write([]byte(`{"error":"rate limit exceeded"}`)); err != nil {
		log.Printf("middleware: write rate limit response: %v", err)
	}
}

// CheckRecoveryRedeemRate limits recovery-code redemption per source IP and
// per target account, so neither one account nor one address can be ground
// against the code space. The IP bucket is checked first so a single IP cannot
// lock out arbitrary victim accounts by draining their per-user buckets.
func CheckRecoveryRedeemRate(username, ip string) error {
	if !recoveryRedeemLimiter.Allow("ip:" + ip) {
		return fmt.Errorf("rate limit exceeded")
	}
	if !recoveryRedeemLimiter.Allow("user:" + username) {
		return fmt.Errorf("rate limit exceeded")
	}
	return nil
}

// CheckInviteGenerationRate checks rate limits for invite generation. Returns error if limited.
func CheckInviteGenerationRate(adminID string) error {
	if !inviteGenerationLimiter.Allow("admin:" + adminID) {
		return fmt.Errorf("rate limit exceeded")
	}
	return nil
}

// gazetteerLimiter throttles place lookups. The address field fires one
// lookup per person per patch they create, so a generous per-user allowance
// is still far above honest use, and the ceiling exists to stop the endpoint
// being used to walk the whole index a token at a time.
var gazetteerLimiter = NewRateLimiterStore(rate.Every(2*time.Second), 15)

// GazetteerRateLimit reports whether this caller may make another place
// lookup. Keyed on the authenticated user where there is one and on the
// client IP otherwise, so one busy instance member cannot exhaust everybody's
// allowance and a forged header cannot mint a fresh bucket.
func GazetteerRateLimit(r *http.Request) bool {
	key := "ip:" + ClientIP(r)
	if user := UserFromContext(r.Context()); user != nil {
		key = "user:" + user.ID
	}
	return gazetteerLimiter.Allow(key)
}

// personalExportLimiter throttles the personal export (docs/adr/012). It is
// one query per author-attributed table, so a person holding the button down
// is the only realistic way to make it expensive. Five up front and one back
// every ten minutes: nobody downloading their own record twice to check it
// ever meets the limit, and a script cannot walk it into a load problem.
var personalExportLimiter = NewRateLimiterStore(rate.Every(10*time.Minute), 5)

// PersonalExportRateLimit reports whether this caller may take another
// personal export. Keyed on the authenticated user — the route is behind
// AuthRequired, so there is always one, and keying on the account rather than
// the address means a shared network never rations one member against
// another.
func PersonalExportRateLimit(r *http.Request) bool {
	if user := UserFromContext(r.Context()); user != nil {
		return personalExportLimiter.Allow("user:" + user.ID)
	}
	return personalExportLimiter.Allow("ip:" + ClientIP(r))
}

// reportLimiter throttles filing reports
// (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md, decision 8).
// A report rings the bell of everybody who answers it, by email too by
// default, and a comment report rings two sets of them a day apart, so an
// account filing without limit is a way to mail the stewards and any patch's
// admins as often as it likes. Ten up front and one back every six minutes:
// somebody reporting a pile-on can report every message in it, and a script
// cannot turn the queue into a mail cannon.
var reportLimiter = NewRateLimiterStore(rate.Every(6*time.Minute), 10)

// ReportRateLimit reports whether this caller may file another report. Keyed
// on the account: the route is behind AuthRequired, and rationing by address
// would ration a shared network's members against each other.
func ReportRateLimit(r *http.Request) bool {
	if user := UserFromContext(r.Context()); user != nil {
		return reportLimiter.Allow("user:" + user.ID)
	}
	return reportLimiter.Allow("ip:" + ClientIP(r))
}

// helpVolunteerLimiter throttles saving an ask to volunteer
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4). An area newly named rings the coordinators who cover it, and
// the handler rings each at most once a day for one person and area; this
// is the brake on the saves themselves, so a script cannot rewrite an ask
// all day. Ten up front and one back every six minutes, as for reports:
// somebody correcting their answers a few times never meets it.
var helpVolunteerLimiter = NewRateLimiterStore(rate.Every(6*time.Minute), 10)

// HelpVolunteerRateLimit reports whether this caller may save another ask to
// volunteer. Keyed on the account, like the report limiter.
func HelpVolunteerRateLimit(r *http.Request) bool {
	if user := UserFromContext(r.Context()); user != nil {
		return helpVolunteerLimiter.Allow("user:" + user.ID)
	}
	return helpVolunteerLimiter.Allow("ip:" + ClientIP(r))
}

// helpRequestLimiter throttles a member asking a patch for help for
// themselves
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md).
// Each request rings the coordinators who cover it, and a request is
// something a person asks for now and then, so it is rationed as a trust
// request is: three up front and one back an hour. A meal train of three
// dated asks goes through at once. A coordinator entering requests for
// people who phoned is not rationed; that is their work.
var helpRequestLimiter = NewRateLimiterStore(rate.Every(time.Hour), 3)

// HelpRequestRateLimit reports whether this caller may ask for help again.
// Keyed on the account, like the trust request limiter.
func HelpRequestRateLimit(r *http.Request) bool {
	if user := UserFromContext(r.Context()); user != nil {
		return helpRequestLimiter.Allow("user:" + user.ID)
	}
	return helpRequestLimiter.Allow("ip:" + ClientIP(r))
}

// trustRequestLimiter throttles asking to be a trusted contributor
// (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md,
// decision 12). Each ask rings every instance admin. One open request per
// person and the thirty days after a decline used to be the only brakes, and
// they were enough while an ask could not be taken back. Now it can, so a
// person could ask, withdraw and ask again for as long as they liked. Three
// up front and one back an hour: somebody who withdrew to fix the patch they
// named asks again at once, and a script cannot ring the stewards all day.
var trustRequestLimiter = NewRateLimiterStore(rate.Every(time.Hour), 3)

// TrustRequestRateLimit reports whether this caller may make another trust
// request. Keyed on the account, like the report limiter: the route is
// behind AuthRequired, and rationing by address would ration a shared
// network's members against each other.
func TrustRequestRateLimit(r *http.Request) bool {
	if user := UserFromContext(r.Context()); user != nil {
		return trustRequestLimiter.Allow("user:" + user.ID)
	}
	return trustRequestLimiter.Allow("ip:" + ClientIP(r))
}

// patchInviteEmailLimiter throttles the invitations a patch admin has the
// quilt mail out (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md).
// Each one is a message to somebody who has not asked for any, sent under
// the quilt's name, so it is rationed per address mailed and not per
// request: twenty up front, enough to invite a whole band and its friends in
// one sitting, and one back every ten minutes after that.
var patchInviteEmailLimiter = NewRateLimiterStore(rate.Every(10*time.Minute), 20)

// PatchInviteEmailRateLimit reports whether this caller may have one more
// invitation mailed. Keyed on the account, like the report limiter: the
// route is behind AuthRequired, and an admin of three patches gets one
// ration, not three.
func PatchInviteEmailRateLimit(r *http.Request) bool {
	if user := UserFromContext(r.Context()); user != nil {
		return patchInviteEmailLimiter.Allow("user:" + user.ID)
	}
	return patchInviteEmailLimiter.Allow("ip:" + ClientIP(r))
}

// memberSeamripLimiter throttles the member seamrip (docs/adr/089). Tighter
// than the personal export above, because the bundle is the whole quilt as
// this person can see it rather than one person's rows: every travelling
// table, queried through a view whose predicates are subqueries. Two a day,
// refilling one every twelve hours. Somebody seeding a fork takes one, and
// maybe a second when the first download failed; nobody has an honest reason
// to take a hundred, and a script that tried would be the cheapest way to
// make a Raspberry Pi unhappy.
var memberSeamripLimiter = NewRateLimiterStore(rate.Every(12*time.Hour), 2)

// MemberSeamripRateLimit reports whether this caller may take another member
// seamrip. Keyed on the account, like the personal export: the route is
// behind AuthRequired, and rationing by address would ration a shared
// network's members against each other.
func MemberSeamripRateLimit(r *http.Request) bool {
	if user := UserFromContext(r.Context()); user != nil {
		return memberSeamripLimiter.Allow("user:" + user.ID)
	}
	return memberSeamripLimiter.Allow("ip:" + ClientIP(r))
}

// suspensionAppealLimiter throttles suspension appeals per account so a
// suspended user whose appeal is answered cannot cycle rapid appeals and flood
// steward notifications. Two up front (allowing a follow-up after an answer),
// refilling one per hour.
var suspensionAppealLimiter = NewRateLimiterStore(rate.Every(time.Hour), 2)

// CheckSuspensionAppealRate limits how often one suspended account may file an
// appeal.
func CheckSuspensionAppealRate(userID string) error {
	if !suspensionAppealLimiter.Allow("user:" + userID) {
		return fmt.Errorf("rate limit exceeded")
	}
	return nil
}
