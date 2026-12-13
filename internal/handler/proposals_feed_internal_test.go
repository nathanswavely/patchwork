package handler

import "testing"

// One function words a proposal's ending for the feed, in the words the
// proposals list uses. An open state has no ending and so no second item.
func TestProposalFeedOutcome(t *testing.T) {
	cases := []struct {
		name          string
		state, status string
		declined      bool
		direct        bool
		want          string
	}{
		{"voting", "voting", "open", false, false, ""},
		{"awaiting the maintainer", "awaiting_admin", "open", false, false, ""},
		{"decided elsewhere", "elsewhere", "open", false, false, ""},
		{"an election taking nominations", "voting", "open", false, false, ""},
		{"approved, not yet applied", "approved", "approved", false, false, "Approved"},
		{"carried and in effect", "in_effect", "approved", false, false, "Approved"},
		{"an advisory vote the maintainer then approved", "in_effect", "approved", false, false, "Approved"},
		{"a settled election that seated a council", "in_effect", "approved", false, false, "Approved"},
		{"a direct change", "in_effect", "approved", false, true, "Applied"},
		{"rejected by a vote", "rejected", "rejected", false, false, "Rejected"},
		{"declined by the maintainer", "rejected", "rejected", true, false, "Declined"},
		{"lapsed", "lapsed", "rejected", false, false, "Not decided"},
		{"an election that settled nothing", "unsettled", "rejected", false, false, "Nobody elected"},
		{"withdrawn", "withdrawn", "withdrawn", false, false, "Withdrawn"},
		{"an old row with no state, open", "", "open", false, false, ""},
		{"an old row with no state, approved", "", "approved", false, false, "Approved"},
		{"an old row with no state, rejected", "", "rejected", false, false, "Rejected"},
	}
	for _, c := range cases {
		if got := proposalFeedOutcome(c.state, c.status, c.declined, c.direct); got != c.want {
			t.Errorf("%s: proposalFeedOutcome(%q, %q, %v, %v) = %q, want %q", c.name, c.state, c.status, c.declined, c.direct, got, c.want)
		}
	}
}
