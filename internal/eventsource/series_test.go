package eventsource

import (
	"testing"
	"time"
)

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load %s: %v", name, err)
	}
	return loc
}

func expandKeys(t *testing.T, r Rule, start time.Time, days int) []SeriesOccurrence {
	t.Helper()
	norm, err := r.Normalize(start)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	occs, err := norm.Expand(start, start, start.AddDate(0, 0, days))
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	return occs
}

// A weekly 7pm is 7pm on the patch's clock in November and still 7pm
// after the clocks change, which is a different UTC hour (docs/adr/065).
// Stepping the instant by 168 hours would slide the rehearsal to 6pm.
func TestWeeklySeriesKeepsItsWallClockAcrossDaylightSaving(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	start := time.Date(2026, 10, 20, 19, 0, 0, 0, ny) // a Tuesday, EDT
	occs := expandKeys(t, Rule{Freq: "weekly"}, start, 28)
	if len(occs) != 5 {
		t.Fatalf("got %d occurrences, want 5: %v", len(occs), occs)
	}
	for _, o := range occs {
		if o.Start.Hour() != 19 || o.Start.Weekday() != time.Tuesday {
			t.Errorf("%s is %s %02d:00, want Tuesday 19:00", o.Key, o.Start.Weekday(), o.Start.Hour())
		}
	}
	before, after := occs[1].Start.UTC().Hour(), occs[2].Start.UTC().Hour() // Oct 27, Nov 3
	if before != 23 || after != 0 {
		t.Errorf("UTC hours either side of the change = %d, %d; want 23, 0", before, after)
	}
}

func TestWeeklySeriesOnSeveralDaysEveryOtherWeek(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	start := time.Date(2027, 3, 1, 18, 30, 0, 0, ny) // Monday
	occs := expandKeys(t, Rule{Freq: "weekly", Interval: 2, Weekdays: []string{"we", "MO"}}, start, 27)
	want := []string{"2027-03-01", "2027-03-03", "2027-03-15", "2027-03-17"}
	if len(occs) != len(want) {
		t.Fatalf("got %v, want %v", occs, want)
	}
	for i, o := range occs {
		if o.Key != want[i] {
			t.Errorf("occurrence %d = %s, want %s", i, o.Key, want[i])
		}
	}
}

// The 31st in a month without one is that month's last day. The other
// reading — no meeting in February, April, June — is what a bare
// BYMONTHDAY=31 does, and it is not what anybody means by "monthly".
func TestMonthlyOnThe31stUsesTheLastDayOfAShortMonth(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	start := time.Date(2027, 1, 31, 12, 0, 0, 0, ny)
	occs := expandKeys(t, Rule{Freq: "monthly_date"}, start, 125)
	want := []string{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30", "2027-05-31"}
	if len(occs) != len(want) {
		t.Fatalf("got %v, want %v", occs, want)
	}
	for i, o := range occs {
		if o.Key != want[i] {
			t.Errorf("occurrence %d = %s, want %s", i, o.Key, want[i])
		}
	}
}

func TestMonthlyOnTheSecondTuesdayAndOnTheLast(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	second := time.Date(2027, 1, 12, 19, 0, 0, 0, ny)
	occs := expandKeys(t, Rule{Freq: "monthly_weekday"}, second, 95)
	for i, want := range []string{"2027-01-12", "2027-02-09", "2027-03-09", "2027-04-13"} {
		if i >= len(occs) || occs[i].Key != want {
			t.Fatalf("second Tuesday: got %v, want %s at %d", occs, want, i)
		}
	}

	// Jan 26 2027 is both the fourth Tuesday and the last. Unasked it is
	// the fourth; asked, it is the last, and March shows the difference.
	fourth := time.Date(2027, 1, 26, 19, 0, 0, 0, ny)
	asFourth := expandKeys(t, Rule{Freq: "monthly_weekday"}, fourth, 70)
	asLast := expandKeys(t, Rule{Freq: "monthly_weekday", Ordinal: -1}, fourth, 70)
	if asFourth[2].Key != "2027-03-23" || asLast[2].Key != "2027-03-30" {
		t.Errorf("fourth = %s, last = %s; want 2027-03-23 and 2027-03-30", asFourth[2].Key, asLast[2].Key)
	}
}

func TestUntilIsTheLastLocalDateInclusive(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	start := time.Date(2027, 3, 2, 21, 0, 0, 0, ny) // 9pm, already the 3rd in UTC
	occs := expandKeys(t, Rule{Freq: "weekly", Until: "2027-03-16"}, start, 60)
	if len(occs) != 3 || occs[2].Key != "2027-03-16" {
		t.Fatalf("got %v, want three dates ending 2027-03-16", occs)
	}
}

// The first date has to be one of the rule's own dates, or every surface
// has to decide whether a Tuesday belongs to a Thursday series.
func TestARuleItsOwnStartDoesNotFitIsRefused(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	tuesday := time.Date(2027, 1, 12, 19, 0, 0, 0, ny)
	for name, r := range map[string]Rule{
		"weekly on another day":   {Freq: "weekly", Weekdays: []string{"th"}},
		"third when it is second": {Freq: "monthly_weekday", Ordinal: 3},
		"last when it is not":     {Freq: "monthly_weekday", Ordinal: -1},
		"an unknown freq":         {Freq: "daily"},
		"an rrule":                {Freq: "FREQ=WEEKLY"},
		"until before the start":  {Freq: "weekly", Until: "2027-01-01"},
		"until that is no date":   {Freq: "weekly", Until: "next spring"},
		"every nine weeks":        {Freq: "weekly", Interval: 9},
		"a weekday that is none":  {Freq: "weekly", Weekdays: []string{"tu", "xx"}},
	} {
		if _, err := r.Normalize(tuesday); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	got, err := Rule{Freq: "weekly"}.Normalize(tuesday)
	if err != nil || len(got.Weekdays) != 1 || got.Weekdays[0] != "tu" || got.Interval != 1 {
		t.Errorf("a bare weekly rule = %+v, %v; want every week on tu", got, err)
	}
}

// The night the clocks go forward has no 2:30am, and the night they go
// back has two 1:30ams. A rule at either hour still puts exactly one
// event on each of those dates: the missing half hour lands at 3:30, and
// the doubled one takes the first.
func TestATimeThatDoesNotExistOrHappensTwiceStillGetsOneDate(t *testing.T) {
	ny := mustZone(t, "America/New_York")

	spring := time.Date(2027, 3, 7, 2, 30, 0, 0, ny) // a Sunday; clocks go forward on the 14th
	occs := expandKeys(t, Rule{Freq: "weekly"}, spring, 14)
	if len(occs) != 3 {
		t.Fatalf("spring: got %d occurrences, want 3: %v", len(occs), occs)
	}
	if gap := occs[1]; gap.Key != "2027-03-14" || gap.Start.Hour() != 3 || gap.Start.Minute() != 30 {
		t.Errorf("the missing 2:30 is %s %s, want 2027-03-14 03:30", gap.Key, gap.Start.Format("15:04"))
	}
	if next := occs[2]; next.Start.Hour() != 2 || next.Start.Minute() != 30 {
		t.Errorf("the week after is %s, want back at 02:30", next.Start.Format("15:04"))
	}

	autumn := time.Date(2026, 10, 25, 1, 30, 0, 0, ny) // a Sunday; clocks go back on Nov 1
	occs = expandKeys(t, Rule{Freq: "weekly"}, autumn, 14)
	if len(occs) != 3 {
		t.Fatalf("autumn: got %d occurrences, want 3: %v", len(occs), occs)
	}
	seen := map[string]bool{}
	for _, o := range occs {
		if seen[o.Key] {
			t.Errorf("%s appears twice", o.Key)
		}
		seen[o.Key] = true
		if o.Start.Hour() != 1 || o.Start.Minute() != 30 {
			t.Errorf("%s is %s, want 01:30", o.Key, o.Start.Format("15:04"))
		}
	}
	if _, offset := occs[1].Start.Zone(); offset != -4*3600 {
		t.Errorf("the doubled 1:30 took offset %d, want the first one (EDT, -4h)", offset)
	}
}
