package notifications

import (
	"sync"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// A block silences exactly four notification types for the person who made it
// (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md, decision 4):
// the blocked person's words and invitations. Everything else is delivered.

// recorder is a second channel that remembers who it was asked to tell.
type recorder struct {
	name string
	mu   sync.Mutex
	to   []string
}

func (r *recorder) Name() string    { return r.name }
func (r *recorder) Available() bool { return true }
func (r *recorder) Send(_ *database.DB, id string, _ Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.to = append(r.to, id)
}

type blockFixture struct {
	db                     *database.DB
	n                      *Notifier
	email                  *recorder
	actor, blocker, fellow string
	node, proposal, notice string
}

func newBlockFixture(t *testing.T) *blockFixture {
	t.Helper()
	db := bulletinDB(t)
	f := &blockFixture{db: db, actor: "actor", blocker: "blocker", fellow: "fellow", node: "room"}
	for _, u := range []string{f.actor, f.blocker, f.fellow} {
		addUser(t, db, u, u)
	}
	addPatch(t, db, f.node, "Room", "")
	for _, u := range []string{f.actor, f.blocker, f.fellow} {
		if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, 'member', 'active')`,
			"m-"+u, u, f.node); err != nil {
			t.Fatal(err)
		}
	}
	f.proposal, f.notice = "prop1", "notice1"
	// The blocker and the fellow are participants in both threads, so the
	// participant audiences reach them.
	if _, err := db.Exec(`INSERT INTO proposals (id, node_id, author_id, title, body) VALUES (?, ?, ?, 'P', 'B')`, f.proposal, f.node, f.blocker); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO proposal_comments (id, proposal_id, author_id, body) VALUES ('pc1', ?, ?, 'hi')`, f.proposal, f.fellow); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO notices (id, node_id, author_id, title, body) VALUES (?, ?, ?, 'N', 'B')`, f.notice, f.node, f.blocker); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO notice_replies (id, notice_id, author_id, body) VALUES ('nr1', ?, ?, 'hi')`, f.notice, f.fellow); err != nil {
		t.Fatal(err)
	}

	f.email = &recorder{name: "email"}
	f.n = &Notifier{DB: db, Channels: []Channel{&InAppChannel{}, f.email}}
	return f
}

func (f *blockFixture) block(t *testing.T) {
	t.Helper()
	if _, err := f.db.Exec(`INSERT INTO blocked_people (blocker_id, blocked_id) VALUES (?, ?)`, f.blocker, f.actor); err != nil {
		t.Fatal(err)
	}
}

func (f *blockFixture) event(typ NotificationType) Event {
	e := Event{Type: typ, NodeID: f.node, NodeSlug: "room", NodeName: "Room", ActorID: f.actor, Title: "t", Link: "/patches/room"}
	switch typ {
	case ProposalComment, ProposalNew:
		e.EntityID = f.proposal
	case NoticeReply, NoticePosted:
		e.EntityID = f.notice
	case MembershipInvited:
		e.TargetID = f.blocker
	}
	return e
}

func (f *blockFixture) count(t *testing.T, user string, typ NotificationType) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type = ?`, user, string(typ)).Scan(&n); err != nil {
		t.Fatalf("count notifications: %v", err)
	}
	return n
}

func TestABlockSilencesTheFourTypesForTheBlockerOnly(t *testing.T) {
	for _, typ := range []NotificationType{ProposalComment, NoticeReply, NoticePosted, MembershipInvited} {
		t.Run(string(typ), func(t *testing.T) {
			f := newBlockFixture(t)
			f.n.Notify(f.event(typ)) // before the block: the blocker is reached
			if typ != MembershipInvited && f.count(t, f.fellow, typ) != 1 {
				t.Fatalf("before any block the fellow should be reached")
			}
			if f.count(t, f.blocker, typ) != 1 {
				t.Fatalf("before any block the blocker should be reached")
			}
			f.block(t)
			f.n.Notify(f.event(typ))
			if got := f.count(t, f.blocker, typ); got != 1 {
				t.Errorf("a block should drop the notification: blocker has %d, want the 1 from before", got)
			}
			if typ != MembershipInvited {
				if got := f.count(t, f.fellow, typ); got != 2 {
					t.Errorf("a third person is unaffected: got %d, want 2", got)
				}
			}
		})
	}
}

func TestABlockHoldsOnEveryChannel(t *testing.T) {
	f := newBlockFixture(t)
	f.block(t)
	// membership.invited is high priority, so it mails by default.
	f.n.Notify(f.event(MembershipInvited))
	if len(f.email.to) != 0 || f.count(t, f.blocker, MembershipInvited) != 0 {
		t.Errorf("neither channel should reach a blocker: email=%v inapp=%d", f.email.to, f.count(t, f.blocker, MembershipInvited))
	}
	// Unblocked, the same event is mailed.
	if _, err := f.db.Exec(`DELETE FROM blocked_people`); err != nil {
		t.Fatalf("lift the block: %v", err)
	}
	f.n.Notify(f.event(MembershipInvited))
	if len(f.email.to) != 1 {
		t.Errorf("sanity: without a block the invitation mails once, got %v", f.email.to)
	}
}

func TestABlockHoldsForCoalescedDelivery(t *testing.T) {
	f := newBlockFixture(t)
	f.block(t)
	f.n.NotifyCoalesced([]Event{f.event(NoticePosted)}, func(evs []Event) Event { return evs[0] })
	if got := f.count(t, f.blocker, NoticePosted); got != 0 {
		t.Errorf("coalesced notice.posted reached a blocker: %d", got)
	}
	if got := f.count(t, f.fellow, NoticePosted); got != 1 {
		t.Errorf("coalesced notice.posted should still reach the fellow: %d", got)
	}
}

// Every other type is delivered, including a vote owed.
func TestABlockLeavesEveryOtherTypeAlone(t *testing.T) {
	f := newBlockFixture(t)
	f.block(t)
	for typ := range TypeRegistry {
		if blockSilenced[typ] {
			continue
		}
		// Only the types addressed by node or by target are checked here; the
		// point is the filter, not each audience's own query.
		meta := TypeRegistry[typ]
		if meta.Audience != AudienceAllMembers && meta.Audience != AudienceSpecificUser {
			continue
		}
		before := f.count(t, f.blocker, typ)
		e := f.event(typ)
		e.TargetID = f.blocker
		f.n.Notify(e)
		if f.count(t, f.blocker, typ) != before+1 {
			t.Errorf("%s should still reach someone who blocked its actor", typ)
		}
	}
	// The four of the block record's decision 4, the two mention types
	// (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md),
	// and an ask to volunteer, which the asker can repeat at will.
	if !blockSilenced[ProposalComment] || !blockSilenced[NoticeMention] || !blockSilenced[ProposalMention] ||
		!blockSilenced[HelpVolunteerAsked] || len(blockSilenced) != 7 {
		t.Errorf("the silenced list must be exactly the four of decision 4, the two mention types and help.volunteer_asked: %v", blockSilenced)
	}
	if blockSilenced[ProposalNew] {
		t.Errorf("proposal.new is a vote owed and must not be silenced")
	}
}
