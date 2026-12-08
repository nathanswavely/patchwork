package handler

import "testing"

func TestPlainNote(t *testing.T) {
	cases := map[string]string{
		"**Ana** orders the _lock_":                             "Ana orders the lock",
		"# Next steps\nSee [the plan](https://x.example/p) now": "Next steps See the plan now",
		"> quoted\n> more":                                      "quoted more",
		"use `make` first":                                      "use make first",
		"plain text":                                            "plain text",
	}
	for in, want := range cases {
		if got := plainNote(in); got != want {
			t.Errorf("plainNote(%q) = %q, want %q", in, got, want)
		}
	}
}
