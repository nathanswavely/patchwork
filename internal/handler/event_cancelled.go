package handler

// Whether an event is marked cancelled
// (docs/adr/2026-12-23-a-cancelled-event-stays-and-says-so.md).
//
// `events.cancelled_at` is the time the mark was made, or NULL for an
// event that is on. The row stays: every list, feed and page that showed
// the event still shows it, and says it is cancelled. The mark is made
// and taken back through UpdateEvent, by whoever may edit that one event,
// so a co-host holding edit rights can call off a date they run. Nobody
// is notified (docs/adr/093).

const badCancelledMessage = "cancelled must be true or false"

// feedTitleSQL is an event's title as a feed or the embed prints it: the
// mark goes in front, because a calendar app or a feed reader shows a
// title and little else.
const feedTitleSQL = `CASE WHEN e.cancelled_at IS NOT NULL THEN 'Cancelled: ' || e.title ELSE e.title END`

// patchedCancelled reads `cancelled` from a partial PATCH and takes it out
// of req. Absent leaves the mark alone. It returns the SET clause to run,
// whether the request asks to mark (as opposed to unmark), and an error
// message, or "" when the field is absent or valid. Marking twice keeps
// the first time.
func patchedCancelled(req map[string]interface{}) (clause string, marks bool, msg string) {
	raw, present := req["cancelled"]
	if !present {
		return "", false, ""
	}
	delete(req, "cancelled")
	v, isBool := raw.(bool)
	if !isBool {
		return "", false, badCancelledMessage
	}
	if v {
		return "cancelled_at = COALESCE(cancelled_at, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))", true, ""
	}
	return "cancelled_at = NULL", false, ""
}
