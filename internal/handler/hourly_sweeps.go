package handler

import "github.com/patchwork-toolkit/patchwork/internal/database"

// RunHourlySweeps is the one list of what the hourly loop does.
//
// The server and the simulation each kept a list by hand and they drifted:
// the simulation never ran SweepReports or LiftEndedBans, so a world it
// advanced was not the world the server would have. Both call this now, and
// TestHourlySweepsAreListedOnce fails if either lists a sweep itself again.
// The order matters: windows close before the people a still-open vote is
// waiting on are told.
func RunHourlySweeps(db *database.DB) {
	SweepElections(db)
	SweepProposals(db)
	SweepReports(db)
	// A ban with an end lifts when it ends
	// (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
	LiftEndedBans(db)
	// A mark that somebody is going is not kept past the reach of their own
	// calendar feed (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md).
	SweepGoing(db)
	// An audit entry keeps the address it came from for 30 days, long
	// enough to troubleshoot and no longer.
	PruneAuditIPs(db)
	// After the windows that closed have closed: the people a still-open vote
	// is waiting on, told once each (docs/adr/093).
	SweepVoteNotices(db)
	// A note's review date, once (docs/adr/2026-12-06-a-decision-says-what-happens-next.md).
	SweepOutcomeReviews(db)
	// A help request keeps its personal details for thirty days after it
	// closes (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
	// decision 17).
	SweepHelpRequests(db)
	// A ring that paced an ask to volunteer, once it paces nothing
	// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
	SweepHelpVolunteerRings(db)
}
