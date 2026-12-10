package eventsource

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// An importer never says whether an event is a paid one
// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
//
// A feed rarely says, and the ones that seem to are the trap: a plugin's
// price field is an amount, a zero or a blank with no way to tell which,
// and a title that shouts a price is an advertisement, not a field. So
// the answer is a person's or it is unsaid.

func TestSync_LeavesAdmissionUnsaidAndNeverRefillsIt(t *testing.T) {
	db := setupTestDB(t)
	shouting := func(summary string) string {
		return vevent("a@test", summary, future(48*time.Hour))
	}
	feed := newFeedServer(t, wrap(shouting("TICKETS $25 at the door, paid entry")))
	sourceID := seedSource(t, db, feed.srv.URL)
	if err := Sync(context.Background(), db, nil, sourceID); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	read := func() (title string, admission *string) {
		t.Helper()
		if err := db.QueryRow(`SELECT title, admission FROM events WHERE source_id = ?`, sourceID).Scan(&title, &admission); err != nil {
			t.Fatalf("read: %v", err)
		}
		return
	}
	if _, a := read(); a != nil {
		t.Fatalf("the importer answered %q from a title", *a)
	}

	// A person's answer, on a row the feed then changes. The sync rewrites
	// what the feed owns and leaves this alone, as it leaves the tier.
	if _, err := db.Exec(`UPDATE events SET admission = 'paid' WHERE source_id = ?`, sourceID); err != nil {
		t.Fatal(err)
	}
	feed.set(wrap(shouting("TICKETS $25 (moved indoors)")), http.StatusOK)
	if err := Sync(context.Background(), db, nil, sourceID); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	title, a := read()
	if !strings.Contains(title, "moved indoors") {
		t.Fatalf("the second sync did not rewrite the row: %q", title)
	}
	if a == nil || *a != "paid" {
		t.Errorf("the sync rewrote a person's answer to %v", a)
	}
}

// The structural half of the same promise: what a parser hands the
// reconciler has nowhere to put a price. Giving Item such a field is a
// decision that belongs in an ADR, not in a parser.
func TestItemHasNowhereToPutAPrice(t *testing.T) {
	typ := reflect.TypeOf(Item{})
	for i := 0; i < typ.NumField(); i++ {
		name := strings.ToLower(typ.Field(i).Name)
		for _, word := range []string{"admission", "free", "price", "cost", "paid"} {
			if strings.Contains(name, word) {
				t.Errorf("Item.%s: an importer does not say what an event costs "+
					"(docs/adr/2026-12-09-an-event-may-say-it-is-paid.md)", typ.Field(i).Name)
			}
		}
	}
}
