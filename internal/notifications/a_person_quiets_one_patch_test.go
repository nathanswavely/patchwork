package notifications

import "testing"

// A person's own level for one patch (issue #557): everything, important
// only, nothing. It only subtracts, it holds on every channel, and what is
// addressed to the person alone rings whatever it says.

func (f *blockFixture) quiet(t *testing.T, user string, level PatchLevel) {
	t.Helper()
	if err := SetPatchLevel(f.db, user, f.node, level); err != nil {
		t.Fatalf("set level: %v", err)
	}
}

func TestNothingDropsThePatchAndKeepsWhatIsAddressedToThePerson(t *testing.T) {
	f := newBlockFixture(t)
	f.quiet(t, f.blocker, PatchLevelNothing)

	for _, typ := range []NotificationType{ProposalNew, ProposalApproved, NoticePosted, NoticeReply, ProposalComment, ProposalDeadline} {
		e := f.event(typ)
		e.TargetID = f.blocker
		f.n.Notify(e)
		if got := f.count(t, f.blocker, typ); got != 0 {
			t.Errorf("%s reached someone who set this patch to nothing", typ)
		}
	}
	// The person beside them hears as before.
	if got := f.count(t, f.fellow, ProposalNew); got != 1 {
		t.Errorf("a quiet setting is one person's: the fellow has %d proposal.new, want 1", got)
	}

	// An answer to a tag suggestion goes to the patch's admins, who are the
	// ones who suggested it, so the quiet person has to be one to be asked.
	if _, err := f.db.Exec(`UPDATE memberships SET role = 'admin' WHERE user_id = ? AND node_id = ?`, f.blocker, f.node); err != nil {
		t.Fatal(err)
	}
	for typ := range addressedToThePerson {
		e := f.event(typ)
		e.TargetID = f.blocker
		f.n.Notify(e)
		if got := f.count(t, f.blocker, typ); got != 1 {
			t.Errorf("%s is addressed to the person and must ring through nothing: got %d", typ, got)
		}
	}
}

func TestImportantOnlyKeepsHighPriority(t *testing.T) {
	f := newBlockFixture(t)
	f.quiet(t, f.blocker, PatchLevelImportant)

	f.n.Notify(f.event(ProposalNew)) // normal
	if got := f.count(t, f.blocker, ProposalNew); got != 0 {
		t.Errorf("a normal-priority type reached someone on important only")
	}
	f.n.Notify(f.event(ProposalApproved)) // high
	if got := f.count(t, f.blocker, ProposalApproved); got != 1 {
		t.Errorf("a high-priority type should pass important only: got %d", got)
	}
}

func TestAQuietPatchIsQuietOnEveryChannel(t *testing.T) {
	f := newBlockFixture(t)
	f.quiet(t, f.blocker, PatchLevelNothing)
	// proposal.approved is high priority, so it mails by default.
	f.n.Notify(f.event(ProposalApproved))
	for _, to := range f.email.to {
		if to == f.blocker {
			t.Errorf("email reached someone who set this patch to nothing")
		}
	}
	if len(f.email.to) == 0 {
		t.Errorf("sanity: the fellow should still be mailed")
	}
}

func TestAQuietPatchHoldsForCoalescedDelivery(t *testing.T) {
	f := newBlockFixture(t)
	f.quiet(t, f.blocker, PatchLevelNothing)
	f.n.NotifyCoalesced([]Event{f.event(NoticePosted)}, func(evs []Event) Event { return evs[0] })
	if got := f.count(t, f.blocker, NoticePosted); got != 0 {
		t.Errorf("coalesced delivery reached a quieted patch: %d", got)
	}
}

// The level never turns anything on: a type the person switched off for the
// whole account stays off in a patch they left on everything, and one the
// patch's admins switched off stays off too.
func TestTheLevelOnlySubtracts(t *testing.T) {
	f := newBlockFixture(t)
	SetUserPreference(f.db, f.blocker, ProposalApproved, "in_app", false)
	f.quiet(t, f.blocker, PatchLevelImportant)
	f.n.Notify(f.event(ProposalApproved))
	if got := f.count(t, f.blocker, ProposalApproved); got != 0 {
		t.Errorf("important only delivered a type the account preference turned off")
	}

	SetCategoryEnabled(f.db, f.node, CategoryMembership, false)
	e := f.event(MembershipRoleChanged)
	e.TargetID = f.blocker
	f.n.Notify(e)
	if got := f.count(t, f.blocker, MembershipRoleChanged); got != 0 {
		t.Errorf("an always-rings type got past a category the patch turned off")
	}
}

// Everything is the absence of a row, and setting it back removes the row.
func TestEverythingStoresNothing(t *testing.T) {
	f := newBlockFixture(t)
	f.quiet(t, f.blocker, PatchLevelNothing)
	f.quiet(t, f.blocker, PatchLevelEverything)
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM patch_notification_levels`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("everything should leave no row: n=%d err=%v", n, err)
	}
	if GetPatchLevel(f.db, f.blocker, f.node) != PatchLevelEverything {
		t.Errorf("no row should read as everything")
	}
}

// An instance admin's queue is not the patch speaking: quieting a patch does
// not quiet a claim on it waiting for a steward.
func TestAQuietPatchDoesNotQuietAStewardsQueue(t *testing.T) {
	f := newBlockFixture(t)
	if _, err := f.db.Exec(`UPDATE users SET role = 'admin' WHERE id = ?`, f.blocker); err != nil {
		t.Fatal(err)
	}
	f.quiet(t, f.blocker, PatchLevelNothing)
	f.n.Notify(f.event(AdminClaimRequest))
	if got := f.count(t, f.blocker, AdminClaimRequest); got != 1 {
		t.Errorf("a steward's queue should ring through a quieted patch: got %d", got)
	}
}
