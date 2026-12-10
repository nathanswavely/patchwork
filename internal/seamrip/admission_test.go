package seamrip

import "testing"

// Whether an event is a paid one travels with the event
// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md), and an
// archive written before the column existed imports as unsaid, never as
// an answer.
func TestAdmissionTravelsAndAnOldArchiveImportsUnsaid(t *testing.T) {
	src := testDB(t)
	seedSource(t, src)
	mustExec(t, src, `UPDATE events SET admission = 'paid' WHERE title = 'Show'`)

	export := func() map[string][]map[string]any {
		files := map[string][]map[string]any{}
		if err := Export(src, func(tab Table, items []map[string]any) error {
			files[tab.File] = items
			return nil
		}); err != nil {
			t.Fatalf("export: %v", err)
		}
		return files
	}
	importInto := func(files map[string][]map[string]any) (paid, said int) {
		dst := testDB(t)
		_, results, err := Import(dst,
			func(file string) ([]map[string]any, error) { return files[file], nil }, nextID)
		if err != nil {
			t.Fatalf("import: %v", err)
		}
		for _, r := range results {
			if r.Skipped > 0 {
				t.Errorf("table %s skipped %d rows", r.Table, r.Skipped)
			}
		}
		return count(t, dst, `SELECT COUNT(*) FROM events WHERE title = 'Show' AND admission = 'paid'`),
			count(t, dst, `SELECT COUNT(*) FROM events WHERE admission IS NOT NULL`)
	}

	if paid, said := importInto(export()); paid != 1 || said != 1 {
		t.Errorf("round trip: %d paid shows and %d answers in all, want 1 and 1", paid, said)
	}

	old := export()
	for _, file := range []string{"events.json", "event_series.json"} {
		for _, row := range old[file] {
			delete(row, "admission")
		}
	}
	if _, said := importInto(old); said != 0 {
		t.Errorf("an archive from before the column imported %d answers, want none", said)
	}
}
