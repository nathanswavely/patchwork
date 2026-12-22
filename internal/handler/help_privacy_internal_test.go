package handler

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The shipped privacy policy states what a patch holds about a person with
// no account who asked it for help, and for how long, and the two numbers
// in it are the code's (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// decision 17). Change a constant and this fails until the sentence says
// the same.
func TestThePrivacyPolicySaysWhatHelpHolds(t *testing.T) {
	days := func(d time.Duration) int { return int(d / (24 * time.Hour)) }
	start := strings.Index(defaultPrivacyPolicy, "**Requests for help.**")
	if start < 0 {
		t.Fatal("the privacy policy has no paragraph on requests for help")
	}
	para := defaultPrivacyPolicy[start:]
	para = para[:strings.Index(para, "\n")]
	for _, claim := range []string{
		fmt.Sprintf("erased %d days after the request closes", days(helpEraseAfter)),
		fmt.Sprintf("closes after %d days if nobody says otherwise", days(helpGivenConfirmAfter)),
		"a name, one way to reach them, an address if they gave one, and what they asked for",
		"coordinators for that kind of help and its admins",
		"only once they accept",
	} {
		if !strings.Contains(para, claim) {
			t.Errorf("the paragraph on requests for help should say %q:\n%s", claim, para)
		}
	}
}
