package handler

import (
	"net/http"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// SetRequireSignature toggles inbound AP signature verification for tests and
// returns the previous value so callers can restore it.
func SetRequireSignature(v bool) bool {
	prev := requireSignature
	requireSignature = v
	return prev
}

// CheckActorBinding exposes the signature/actor binding check to tests.
func CheckActorBinding(verifiedActor string, activity map[string]interface{}) error {
	return checkActorBinding(verifiedActor, activity)
}

// Suggested tags (docs/adr/114). These expose the unexported tag layer so the
// boundary rules can be asserted from the external test package.

func NormalizeTagNameForTest(raw string) string { return normalizeTagName(raw) }

func ResolveTagIDsForTest(db *database.DB, names []string) ([]string, string) {
	return resolveTagIDs(db, names)
}

func SetNodeTagsForTest(db *database.DB, nodeID string, tagIDs []string) error {
	return setNodeTags(db, nodeID, tagIDs)
}

func SuggestTagsForNodeForTest(db *database.DB, nodeID, userID string, names []string) (int, string) {
	return suggestTagsForNode(db, nodeID, userID, names)
}

// ThresholdMetForTest exposes the pass rule so its edges can be tabled.
func ThresholdMetForTest(threshold string, approve, reject int) bool {
	return thresholdMet(threshold, approve, reject)
}

// The update notice (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
// The release source is the network, so tests stand in for it.

type ReleaseForTest = releaseInfo

// StubReleaseSource replaces the fetch and returns a func that restores it.
func StubReleaseSource(f func(source string) (*ReleaseForTest, error)) func() {
	prev := fetchRelease
	fetchRelease = f
	return func() { fetchRelease = prev }
}

func ReleaseRequestForTest(source string) (*http.Request, error) { return releaseRequest(source) }

func ParseReleaseForTest(body []byte) (*ReleaseForTest, error) { return parseRelease(body) }

// SetMaterializeNowForTest replaces the clock a series save measures its
// horizon from, and returns a func that restores it.
func SetMaterializeNowForTest(f func() time.Time) func() {
	prev := materializeNow
	materializeNow = f
	return func() { materializeNow = prev }
}
