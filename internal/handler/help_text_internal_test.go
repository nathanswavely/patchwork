package handler

import "testing"

// The Unicode line and paragraph separators are not control characters, so
// nothing else in cleanHelpText catches them. They are line endings and are
// stored as one.
func TestHelpTextStoresEveryLineEndingAsANewline(t *testing.T) {
	got, err := cleanHelpText("one\u2028two\u2029three\r\nfour\rfive", "Guidelines", 100)
	if err != nil {
		t.Fatal(err)
	}
	if want := "one\ntwo\nthree\nfour\nfive"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
