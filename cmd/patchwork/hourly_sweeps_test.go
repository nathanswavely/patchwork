package main

import (
	"os"
	"regexp"
	"testing"
)

// The server and the simulation each listed the hourly sweeps by hand and
// drifted: the simulation never ran SweepReports or LiftEndedBans. The list
// lives in handler.RunHourlySweeps, and neither caller may name a sweep
// itself, or the next one added will reach one of them and not the other.
// Any mention, not just a call: a sweep passed as a function value, or with
// a space before the paren, is the same drift.
var directSweep = regexp.MustCompile(`handler\.(Sweep\w*|LiftEndedBans)\b`)

func TestHourlySweepsAreListedOnce(t *testing.T) {
	for _, path := range []string{"main.go", "../sim/main.go"} {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if m := directSweep.Find(src); m != nil {
			t.Errorf("%s calls %s directly; add it to handler.RunHourlySweeps and call that instead", path, m)
		}
	}
}
