// Package settings reads and writes the instance_settings table: the
// community-editable identity overrides introduced by docs/adr/014.
//
// A value here overrides the corresponding patchwork.yaml field at request
// time; the yaml value remains the bootstrap default. Deployment concerns
// (domain, ports, SMTP, federation) deliberately have no keys here.
package settings

import (
	"database/sql"
	"strings"
	"sync/atomic"

	// The distroless image ships no tzdata, and a configured zone name has
	// to resolve wherever the binary runs.
	_ "time/tzdata"

	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// Setting keys. Keep this list short on purpose — every key added here is
// a promise that the instance admin can change it from the UI.
const (
	KeyName        = "instance_name"
	KeyDescription = "instance_description"

	// The quilt icon is a drafted block, stored as JSON — a block plus the
	// fabrics it is pieced from (docs/adr/043). No key means the quilt
	// wears a starter block assigned from its name.
	KeyIconDesign = "icon_design"

	// Legal documents (docs/adr/028): a stored value replaces the shipped
	// default template wholesale; no key means the default is in effect.
	KeyLegalPrivacy = "legal_privacy"
	KeyLegalTerms   = "legal_terms"

	// The stewards' part of the AI page
	// (docs/adr/2026-10-20-the-site-says-where-ai-is.md): what the people
	// running this quilt do and ask of members. Unlike the legal documents
	// it replaces nothing; no key means the stewards have written nothing,
	// and the project part above it is never editable.
	KeyAIPageStewards = "ai_page_stewards"

	// Quilt policy (docs/adr/037): "true" hides amended-lining patches from
	// discovery for everyone. The per-user twin is users.hide_amended_linings;
	// strictest wins — the user switch can hide more, never reveal more.
	KeyHideAmendedLinings = "hide_amended_linings"

	// Where this quilt keeps time (docs/adr/045): an IANA zone name, the
	// bottom rung of the chain an event's zone resolves through. Overrides
	// geographic.timezone in patchwork.yaml. Editable here rather than only
	// in yaml because getting it wrong is visible — every event renders
	// hours off — and the fix should not need a redeploy.
	KeyTimezone = "instance_timezone"

	// Usage counts (docs/adr/2026-09-18-counting-visitors-without-watching-anyone.md):
	// "true" counts page views per route per day and distinct visitors per
	// day on the server. Off by default: the shipped privacy policy says
	// what the switch says, and a fork starts by counting nothing.
	KeyUsageStats = "usage_stats"

	// Intro emails to the owners of unclaimed patches
	// (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md).
	// "false" turns the feature off for a quilt that would rather write to
	// nobody who did not ask first; absent or anything else means on. The
	// template key holds a JSON object replacing the shipped text wholesale,
	// the way the legal documents do; no key means the default is in effect.
	KeyOutreachEnabled  = "outreach_enabled"
	KeyOutreachTemplate = "outreach_template"

	// Whether posts are asked if AI made them
	// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md): "off",
	// "optional" or "required". Absent means optional, which is what the
	// software ships: the question costs little and blocks nothing.
	KeyAIDisclosure = "ai_disclosure"

	// New accounts by invitation only
	// (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md):
	// "true" means an address with no account cannot finish signup by link
	// or code, and an invite link is the only way to a new account. Absent
	// or anything else means open, which is what the software ships.
	KeyInviteOnly = "invite_only"

	// The home patch
	// (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md): the
	// id of one ordinary patch that first-run surfaces offer a newcomer to
	// join. No key means no offer anywhere, which is what the software
	// ships. An id and not a slug, so it never comes to mean another patch.
	KeyHomePatch = "home_patch"
	// Checking for a newer release
	// (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
	// "true" lets the server fetch the release source's release.json once a
	// day. Off by default: the server makes no outside call an operator did
	// not choose. KeyUpdateState is what the last check found, a JSON
	// object the server writes; it is the one key here no admin edits.
	KeyUpdateCheck = "update_check"
	KeyUpdateState = "update_state"

	// The What's new page (same record): one Markdown document the stewards
	// write, and its answer to whether AI made it. No key means the quilt
	// keeps no such page, and the page answers 404.
	KeyWhatsNew      = "whats_new"
	KeyWhatsNewAIUse = "whats_new_ai_use"
)

// The three AI disclosure modes. Optional is the default.
const (
	AIDisclosureOff      = "off"
	AIDisclosureOptional = "optional"
	AIDisclosureRequired = "required"
)

// ValidAIDisclosure reports whether v is one of the three modes.
func ValidAIDisclosure(v string) bool {
	return v == AIDisclosureOff || v == AIDisclosureOptional || v == AIDisclosureRequired
}

// AIDisclosure returns this quilt's disclosure mode. A stored value that is
// not a mode reads as the default rather than as off, so a bad row never
// stops the question being asked.
func AIDisclosure(db *database.DB) string {
	if v, ok := Get(db, KeyAIDisclosure); ok && ValidAIDisclosure(v) {
		return v
	}
	return AIDisclosureOptional
}

// OutreachEnabled reports whether intro emails may be sent on this quilt,
// and whether its unclaimed patches offer visitors a link to send their
// owners (docs/adr/2026-12-05-anyone-can-tell-the-owner.md).
// On unless an admin switched it off: the default matches the assumption
// a young quilt starts with, which is that its listings want their owners.
func OutreachEnabled(db *database.DB) bool {
	v, ok := Get(db, KeyOutreachEnabled)
	return !ok || v != "false"
}

// rowQuerier is satisfied by *database.DB and *sql.Tx, so a setting that
// gates a write can be read inside the transaction that does it.
type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

// InviteOnly reports whether this quilt takes new accounts by invitation
// only. It says what the switch says; the first account on a fresh quilt is
// exempt, and auth applies that rule rather than this function.
func InviteOnly(q rowQuerier) bool {
	var v string
	if err := q.QueryRow(`SELECT value FROM instance_settings WHERE key = ?`, KeyInviteOnly).Scan(&v); err != nil {
		return false
	}
	return v == "true"
}

// UpdateCheckEnabled reports whether an admin has turned update checks on.
func UpdateCheckEnabled(db *database.DB) bool {
	v, _ := Get(db, KeyUpdateCheck)
	return v == "true"
}

// HasWhatsNew reports whether the stewards have written a What's new page.
func HasWhatsNew(db *database.DB) bool {
	v, _ := Get(db, KeyWhatsNew)
	return strings.TrimSpace(v) != ""
}

// UsageStatsEnabled reports whether the admin has turned visitor counting on.
func UsageStatsEnabled(db *database.DB) bool {
	v, _ := Get(db, KeyUsageStats)
	return v == "true"
}

// Get returns the stored value for key and whether it exists.
func Get(db *database.DB, key string) (string, bool) {
	var v string
	err := db.QueryRow(`SELECT value FROM instance_settings WHERE key = ?`, key).Scan(&v)
	if err != nil {
		return "", false
	}
	return v, true
}

// GetDetailed returns the stored value and its updated_at timestamp.
func GetDetailed(db *database.DB, key string) (value, updatedAt string, ok bool) {
	err := db.QueryRow(`SELECT value, updated_at FROM instance_settings WHERE key = ?`, key).
		Scan(&value, &updatedAt)
	if err != nil {
		return "", "", false
	}
	return value, updatedAt, true
}

// Set upserts a value for key.
func Set(db *database.DB, key, value string) error {
	_, err := db.Exec(`INSERT INTO instance_settings (key, value, updated_at)
		VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value)
	return err
}

// Unset removes a key, restoring the patchwork.yaml default.
func Unset(db *database.DB, key string) error {
	_, err := db.Exec(`DELETE FROM instance_settings WHERE key = ?`, key)
	return err
}

// EffectiveName returns the DB-overridden instance name, falling back to
// the patchwork.yaml value.
func EffectiveName(db *database.DB, cfg *config.Config) string {
	if v, ok := Get(db, KeyName); ok && v != "" {
		return v
	}
	return cfg.Instance.Name
}

// EffectiveDescription returns the DB-overridden instance description,
// falling back to the patchwork.yaml value.
func EffectiveDescription(db *database.DB, cfg *config.Config) string {
	if v, ok := Get(db, KeyDescription); ok && v != "" {
		return v
	}
	return cfg.Instance.Description
}

// timezoneDefault holds the patchwork.yaml zone, recorded once at startup.
//
// The other Effective* helpers take the whole config, which works because
// their callers already hold one. This one is read while building event
// payloads — the events list, a patch profile, every feed — and threading
// a config pointer through all of them to reach a single string would be
// churn in service of consistency alone. The domain has the same shape and
// the same answer: ap.SetDomain at startup, ap.GetDomain() at the call.
var timezoneDefault atomic.Pointer[string]

// SetTimezoneDefault records the configured zone. Called once at startup,
// before anything serves a request or syncs a feed.
func SetTimezoneDefault(name string) {
	name = strings.TrimSpace(name)
	timezoneDefault.Store(&name)
}

// EffectiveTimezone returns the quilt's zone: the admin's override, else
// the configured default, else UTC. Never empty — a caller resolving an
// event's zone needs a terminating rung, and "no answer" is not one.
func EffectiveTimezone(db *database.DB) string {
	stored := ""
	if v, ok := Get(db, KeyTimezone); ok {
		stored = v
	}
	return EffectiveTimezoneWith(stored)
}

// EffectiveTimezoneWith is what EffectiveTimezone would answer if the stored
// override were this one — "" meaning none, which falls through to the
// configured default.
//
// Asking that question of a value the database does not hold yet is what a
// zone change has to do before it writes: the count of events whose reading
// would move is the difference between the zone now and the zone after, and
// the second is not readable anywhere until it is too late to refuse
// (docs/adr/105).
func EffectiveTimezoneWith(override string) string {
	if v := strings.TrimSpace(override); v != "" {
		return v
	}
	if p := timezoneDefault.Load(); p != nil && *p != "" {
		return *p
	}
	return "UTC"
}

// ValidTimezone reports whether name is a zone a patch, an event or this
// quilt may keep time in. The distroless image carries no tzdata, so the
// answer comes from the embedded copy rather than the host.
//
// Delegated to config so the API write paths and patchwork.yaml refuse
// the same names for the same reason — notably the fixed-offset
// compatibility entries time.LoadLocation happily resolves. See
// config.ValidTimezone for why "EST" is not a timezone.
func ValidTimezone(name string) bool {
	return config.ValidTimezone(name)
}

// BadTimezoneMessage is the correction every refusal carries.
const BadTimezoneMessage = config.BadTimezoneMessage
