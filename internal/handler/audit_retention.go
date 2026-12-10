package handler

// How long the audit log keeps the address an act came from.
//
// An IP is for troubleshooting what just happened: a burst of failed
// sign-ins, an account acting from somewhere its owner says it was not. A
// month covers that, and past it an address on every entry is a record of
// where everybody was, kept forever and readable by every instance admin.
// The entry itself stays: what was done, by whom, to what, and when.

import (
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// auditIPRetention is how long an audit entry keeps its IP address. The
// shipped privacy policy states this number; change one and change the
// other.
const auditIPRetention = 30 * 24 * time.Hour

// PruneAuditIPs blanks the IP address on every audit entry older than
// auditIPRetention. Run by the hourly sweep; it returns how many entries it
// changed.
func PruneAuditIPs(db *database.DB) int64 {
	cutoff := clock.Format(time.Now().UTC().Add(-auditIPRetention))
	res, err := db.Exec(
		`UPDATE audit_log SET ip_address = '' WHERE created_at < ? AND ip_address != ''`, cutoff,
	)
	if err != nil {
		log.Printf("audit: pruning IP addresses: %v", err)
		return 0
	}
	n, _ := res.RowsAffected()
	return n
}
