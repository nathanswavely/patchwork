package notifications

import (
	"errors"
	"io"
	"mime/quotedprintable"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

func TestAudienceNoticeParticipants_ExcludesFormerBannedFollowerSuspendedDeleted(t *testing.T) {
	db := bulletinDB(t)
	n := NewNotifier(db)

	nodeID := "notice-room"
	addPatch(t, db, nodeID, "Notice Room", "")

	users := []struct {
		id, role, status string
		suspended        bool
		deleted          bool
		wantNotified     bool
	}{
		{"author", "member", "active", false, false, true},
		{"active-member", "member", "active", false, false, true},
		{"active-admin", "admin", "active", false, false, true},
		{"replier", "member", "active", false, false, false}, // actor excluded
		{"former", "member", "left", false, false, false},
		{"banned", "member", "banned", false, false, false},
		{"follower", "follower", "active", false, false, false},
		{"suspended", "member", "active", true, false, false},
		{"deleted", "member", "active", false, true, false},
	}

	for _, u := range users {
		addUser(t, db, u.id, u.id)
		if u.suspended {
			if _, err := db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, clock.Now(), u.id); err != nil {
				t.Fatal(err)
			}
		}
		if u.deleted {
			if _, err := db.Exec(`UPDATE users SET deleted_at = ? WHERE id = ?`, clock.Now(), u.id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, ?, ?)`,
			"mem-"+u.id, u.id, nodeID, u.role, u.status); err != nil {
			t.Fatal(err)
		}
	}

	noticeID := "notice-1"
	if _, err := db.Exec(`INSERT INTO notices (id, node_id, author_id, title, body) VALUES (?, ?, 'author', 'Hi', 'Body')`,
		noticeID, nodeID); err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if u.id == "author" {
			continue
		}
		if _, err := db.Exec(`INSERT INTO notice_replies (id, notice_id, author_id, body) VALUES (?, ?, ?, 'reply')`,
			"rep-"+u.id, noticeID, u.id); err != nil {
			t.Fatal(err)
		}
	}

	n.Notify(Event{
		Type:     NoticeReply,
		NodeID:   nodeID,
		NodeSlug: nodeID,
		NodeName: "Notice Room",
		ActorID:  "replier",
		EntityID: noticeID,
		Title:    "New reply",
		Link:     "/patches/notice-room",
	})

	for _, u := range users {
		got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND type = ?`, u.id, string(NoticeReply))
		want := 0
		if u.wantNotified {
			want = 1
		}
		if got != want {
			t.Errorf("user %s (role=%s status=%s susp=%v del=%v): got %d notifications, want %d",
				u.id, u.role, u.status, u.suspended, u.deleted, got, want)
		}
	}
}

// The audience is the proposal's read gate (canReadGovernanceRecord), which
// a public record opens to anyone whatever the patch's visibility, so a
// former participant still hears; a suspended one does not.
func TestAudienceParticipants_PublicRecordOnPrivatePatchAndSuspended(t *testing.T) {
	db := bulletinDB(t)
	n := NewNotifier(db)

	nodeID := "priv-room"
	addPatch(t, db, nodeID, "Private Room", "")
	if _, err := db.Exec(`UPDATE nodes SET visibility = 'private', public_governance_record = 'everyone' WHERE id = ?`, nodeID); err != nil {
		t.Fatal(err)
	}

	for _, spec := range []struct {
		id, status string
		suspended  bool
	}{
		{"actor", "active", false},
		{"active", "active", false},
		{"former", "left", false},
		{"suspended", "active", true},
	} {
		addUser(t, db, spec.id, spec.id)
		if spec.suspended {
			if _, err := db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, clock.Now(), spec.id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, 'member', ?)`,
			"m-"+spec.id, spec.id, nodeID, spec.status); err != nil {
			t.Fatal(err)
		}
	}

	propID := "prop-priv"
	if _, err := db.Exec(`INSERT INTO proposals (id, node_id, author_id, title, body) VALUES (?, ?, 'active', 'P', 'B')`,
		propID, nodeID); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"former", "suspended"} {
		if _, err := db.Exec(`INSERT INTO votes (id, proposal_id, user_id, value) VALUES (?, ?, ?, 'approve')`,
			"v-"+uid, propID, uid); err != nil {
			t.Fatal(err)
		}
	}

	n.Notify(Event{
		Type:     ProposalComment,
		NodeID:   nodeID,
		NodeSlug: nodeID,
		NodeName: "Private Room",
		ActorID:  "actor",
		EntityID: propID,
		Title:    "Comment",
		Link:     "/patches/priv-room",
	})

	if got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE user_id = 'active'`); got != 1 {
		t.Errorf("active participant should be notified, got %d", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE user_id = 'former'`); got != 1 {
		t.Errorf("former participant who can still read the public record should be notified, got %d", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE user_id = 'suspended'`); got != 0 {
		t.Errorf("suspended participant must not be notified, got %d", got)
	}
}

func TestSuspendedUsersExcludedExceptLabelReply(t *testing.T) {
	db := bulletinDB(t)

	var mu sync.Mutex
	var mailedTo []string
	var wg sync.WaitGroup
	origSend := sendMail
	sendMail = func(_ config.SMTP, to []string, _ []byte) error {
		mu.Lock()
		mailedTo = append(mailedTo, to...)
		mu.Unlock()
		wg.Done()
		return nil
	}
	t.Cleanup(func() { sendMail = origSend })

	ec := &EmailChannel{
		SMTP:         &config.SMTP{Host: "127.0.0.1", Port: 2525, From: "noreply@example.org"},
		Domain:       "quilt.example.org",
		InstanceName: "Quilt",
	}
	n := &Notifier{DB: db, Channels: []Channel{&InAppChannel{}, ec}}

	nodeID := "susp-patch"
	addPatch(t, db, nodeID, "Patch", "")

	for _, spec := range []struct {
		id, email, sysRole, patchRole string
		suspended, deleted            bool
	}{
		{"live-admin", "live-admin@example.org", "admin", "admin", false, false},
		{"susp-admin", "susp-admin@example.org", "admin", "admin", true, false},
		{"susp-member", "susp-member@example.org", "member", "member", true, false},
		{"del-user", "del-user@example.org", "member", "member", false, true},
	} {
		addUser(t, db, spec.id, spec.id)
		if _, err := db.Exec(`UPDATE users SET email = ?, role = ? WHERE id = ?`, spec.email, spec.sysRole, spec.id); err != nil {
			t.Fatal(err)
		}
		if spec.suspended {
			if _, err := db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, clock.Now(), spec.id); err != nil {
				t.Fatal(err)
			}
		}
		if spec.deleted {
			if _, err := db.Exec(`UPDATE users SET deleted_at = ? WHERE id = ?`, clock.Now(), spec.id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(`INSERT INTO memberships (id, user_id, node_id, role, status) VALUES (?, ?, ?, ?, 'active')`,
			"m-"+spec.id, spec.id, nodeID, spec.patchRole); err != nil {
			t.Fatal(err)
		}
		subscribe(t, db, spec.id, true)
	}

	// Patch-wide, patch-admin, site-admin, subscriber, and specific-user notices
	// must all exclude suspended and deleted accounts.
	n.Notify(Event{Type: ProposalNew, NodeID: nodeID, Title: "P"})
	n.Notify(Event{Type: MembershipJoined, NodeID: nodeID, Title: "J"})
	wg.Add(1) // AdminClaimRequest is High priority -> emails live-admin only
	n.Notify(Event{Type: AdminClaimRequest, Title: "C"})
	n.Notify(Event{Type: QuiltBulletin, Title: "B"})
	n.Notify(Event{Type: MembershipApproved, NodeID: nodeID, TargetID: "susp-member", Title: "A"})
	// Direct EmailChannel.Send guard for non-LabelReply to a suspended user.
	ec.Send(db, "susp-member", Event{Type: MembershipApproved, Title: "Direct"})

	// LabelReply IS delivered to a suspended user (appeal reply), on both in-app
	// and email, while still excluding deleted users.
	wg.Add(1) // LabelReply to susp-member
	n.Notify(Event{Type: LabelReply, TargetID: "susp-member", Title: "Reply", Body: "We reviewed your appeal."})
	n.Notify(Event{Type: LabelReply, TargetID: "del-user", Title: "Reply", Body: "Deleted."})

	wg.Wait()

	if got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE user_id = 'susp-admin'`); got != 0 {
		t.Errorf("suspended admin received %d notifications, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE user_id = 'del-user'`); got != 0 {
		t.Errorf("deleted user received %d notifications, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE user_id = 'susp-member' AND type != ?`, string(LabelReply)); got != 0 {
		t.Errorf("suspended member received %d non-LabelReply notifications, want 0", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE user_id = 'susp-member' AND type = ?`, string(LabelReply)); got != 1 {
		t.Errorf("suspended member received %d LabelReply notifications, want 1", got)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(mailedTo) != 2 {
		t.Fatalf("emailed %v, want live-admin and susp-member (LabelReply only)", mailedTo)
	}
	joined := strings.Join(mailedTo, ",")
	if !strings.Contains(joined, "live-admin@example.org") || !strings.Contains(joined, "susp-member@example.org") {
		t.Errorf("unexpected email recipients: %v", mailedTo)
	}
}

func TestEmailChannel_SanitizesHeadersEscapesLinksAndBoundsConcurrency(t *testing.T) {
	db := bulletinDB(t)
	addUser(t, db, "u1", "u1")
	if _, err := db.Exec(`UPDATE users SET email = 'u1@example.org' WHERE id = 'u1'`); err != nil {
		t.Fatal(err)
	}

	var (
		mu       sync.Mutex
		captured []string
		active   int32
		peak     int32
		wg       sync.WaitGroup
	)
	origSend := sendMail
	sendMail = func(_ config.SMTP, _ []string, msg []byte) error {
		cur := atomic.AddInt32(&active, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if cur <= p || atomic.CompareAndSwapInt32(&peak, p, cur) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		mu.Lock()
		captured = append(captured, string(msg))
		mu.Unlock()
		atomic.AddInt32(&active, -1)
		wg.Done()
		return nil
	}
	t.Cleanup(func() { sendMail = origSend })

	ec := &EmailChannel{
		SMTP:         &config.SMTP{Host: "127.0.0.1", Port: 2525, From: "from@example.org\r\nX-Injected: yes"},
		Domain:       `quilt.example.org"><script>x</script>`,
		InstanceName: "Quilt <Test>",
		semCh:        make(chan struct{}, 2),
	}

	const total = 6
	wg.Add(total)
	for i := 0; i < total; i++ {
		ec.Send(db, "u1", Event{
			Type:     MembershipApproved,
			NodeName: "Patch\r\nBcc: evil@example.org",
			Title:    "Hello\nX-Evil: 1",
			Body:     "<b>body</b>",
			Link:     `/patches/p?a=1&b="><img src=x>`,
		})
	}
	wg.Wait()

	if got := atomic.LoadInt32(&peak); got > 2 {
		t.Errorf("peak concurrent SMTP sends = %d, want <= 2", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(captured) != total {
		t.Fatalf("captured %d emails, want %d", len(captured), total)
	}
	parts := strings.SplitN(captured[0], "\r\n\r\n", 2)
	if len(parts) != 2 {
		t.Fatalf("expected RFC 5322 header/body split, got %q", captured[0])
	}
	headers, body := parts[0], parts[1]
	for _, line := range strings.Split(headers, "\r\n") {
		if strings.HasPrefix(strings.ToLower(line), "bcc:") ||
			strings.HasPrefix(strings.ToLower(line), "x-evil:") ||
			strings.HasPrefix(strings.ToLower(line), "x-injected:") {
			t.Errorf("header injection succeeded: %q", line)
		}
	}
	// The message carries a text part, where markup is only characters, and
	// an HTML part, which is the one a client renders.
	i := strings.Index(body, "Content-Type: text/html")
	if i < 0 {
		t.Fatalf("no HTML part in email body: %s", body)
	}
	raw := body[i:]
	raw = raw[strings.Index(raw, "\r\n\r\n")+4:]
	decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(raw[:strings.Index(raw, "\r\n--pw-")])))
	if err != nil {
		t.Fatal(err)
	}
	htmlPart := string(decoded)
	if !strings.Contains(htmlPart, "&lt;b&gt;body&lt;/b&gt;") {
		t.Fatalf("the HTML part does not carry the escaped body: %s", htmlPart)
	}
	if strings.Contains(htmlPart, `"><script>`) || strings.Contains(htmlPart, `"><img src=x`) {
		t.Errorf("unescaped href attribute in email body: %s", htmlPart)
	}
}

func TestCheckClaimSetupExpiring_DeduplicatesViaTellOnce(t *testing.T) {
	db := sweepDB(t)
	emailRec := &recorder{name: "email"}
	n := &Notifier{DB: db, Channels: []Channel{&InAppChannel{}, emailRec}}

	owner := seedPerson(t, db, "claim-owner")
	claimant := seedPerson(t, db, "claimant")
	nodeID := auth.NewUUIDv7()
	if _, err := db.Exec(
		`INSERT INTO nodes (id, owner_id, name, slug, description, visibility, membership_policy, status)
		 VALUES (?, ?, 'Claim Patch', 'claim-patch', '', 'public', 'open', 'unclaimed')`,
		nodeID, owner); err != nil {
		t.Fatal(err)
	}
	claimID := auth.NewUUIDv7()
	expiresAt := clock.Format(time.Now().Add(24 * time.Hour))
	if _, err := db.Exec(
		`INSERT INTO claim_requests (id, node_id, user_id, email, method, status, setup_expires_at)
		 VALUES (?, ?, ?, 'claimant@example.org', 'manual', 'approved', ?)`,
		claimID, nodeID, claimant, expiresAt); err != nil {
		t.Fatal(err)
	}

	// Disable in_app so the notifications table stays empty; email still fires once.
	if _, err := db.Exec(
		`INSERT INTO notification_preferences (id, user_id, notification_type, channel, enabled)
		 VALUES (?, ?, ?, 'in_app', 0)`,
		auth.NewUUIDv7(), claimant, string(ClaimSetupExpiring)); err != nil {
		t.Fatal(err)
	}

	checkClaimSetupExpiring(n)
	checkClaimSetupExpiring(n)

	if len(emailRec.to) != 1 {
		t.Errorf("email sent %d times with in_app disabled, want 1", len(emailRec.to))
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM notification_reminders_sent WHERE entity_type = 'claim_request' AND entity_id = ? AND reminder_type = 'setup_expiring'`, claimID); got != 1 {
		t.Errorf("reminder sent rows = %d, want 1", got)
	}

	// Also verify deleting notifications row does not re-trigger for another claim.
	claimID2 := auth.NewUUIDv7()
	if _, err := db.Exec(`DELETE FROM notification_preferences WHERE user_id = ?`, claimant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO claim_requests (id, node_id, user_id, email, method, status, setup_expires_at)
		 VALUES (?, ?, ?, 'claimant@example.org', 'manual', 'approved', ?)`,
		claimID2, nodeID, claimant, expiresAt); err != nil {
		t.Fatal(err)
	}
	checkClaimSetupExpiring(n)
	if _, err := db.Exec(`DELETE FROM notifications WHERE user_id = ?`, claimant); err != nil {
		t.Fatal(err)
	}
	checkClaimSetupExpiring(n)
	if len(emailRec.to) != 2 {
		t.Errorf("email sent %d total times after deleting in-app row, want 2", len(emailRec.to))
	}
}

func TestVacateSeat_RollsBackMembershipWhenSeatUpdateFails(t *testing.T) {
	db := sweepDB(t)
	n := NewNotifier(db)
	nodeID := seedPatchGC(t, db, "atomic-vacate",
		`{"inactivity_days":30,"leadership_model":"elected","admin_term_months":12}`)

	chair := seedPerson(t, db, "atomicchair")
	memID := seedSeat(t, db, chair, nodeID, "admin", 500)
	seedChair(t, db, nodeID, chair, time.Now().UTC().AddDate(1, 0, 0).Format("2006-01-02"))

	if _, err := db.Exec(`CREATE TRIGGER fail_seat_vacate BEFORE UPDATE ON seats BEGIN SELECT RAISE(ABORT, 'seat io error'); END;`); err != nil {
		t.Fatal(err)
	}

	if vacateSeat(n, nodeID, "atomic-vacate", "atomic-vacate", memID, chair, true) {
		t.Fatal("expected vacateSeat to fail when seat update aborts")
	}
	if got := roleOfSeat(t, db, memID); got != "admin" {
		t.Errorf("membership role = %q after rolled-back vacate, want admin", got)
	}
}

func TestSweepNode_SuspendedSoleAdminRecoversAndExcludesSuspendedFromInterim(t *testing.T) {
	db := sweepDB(t)
	n := NewNotifier(db)

	// A freshly created patch with no memberships at all must not trigger recovery.
	emptyNode := seedPatch(t, db, "never-had-admins", "longest_tenure", 30)

	// A patch whose sole admin was suspended, with one suspended member and one live member.
	nodeID := seedPatch(t, db, "susp-sole", "longest_tenure", 30)
	soleAdmin := seedPerson(t, db, "soleadmin")
	seedSeat(t, db, soleAdmin, nodeID, "admin", 400)
	if _, err := db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, clock.Now(), soleAdmin); err != nil {
		t.Fatal(err)
	}

	suspMember := seedPerson(t, db, "suspmember")
	seedSeat(t, db, suspMember, nodeID, "member", 350)
	seedEventBy(t, db, nodeID, suspMember, 2)
	if _, err := db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, clock.Now(), suspMember); err != nil {
		t.Fatal(err)
	}

	liveMember := seedPerson(t, db, "livemember")
	seedSeat(t, db, liveMember, nodeID, "member", 200)
	seedEventBy(t, db, nodeID, liveMember, 2)

	SweepInactiveAdmins(n)
	SweepInactiveAdmins(n) // idempotent on second pass

	if got := countRows(t, db, `SELECT COUNT(*) FROM notification_reminders_sent WHERE entity_id = ?`, emptyNode); got != 0 {
		t.Errorf("empty fixture patch triggered %d reminders, want 0", got)
	}
	if !openOffer(t, db, nodeID, liveMember) {
		t.Error("expected live member to receive interim offer")
	}
	if openOffer(t, db, nodeID, suspMember) {
		t.Error("suspended member must not receive interim offer")
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM notifications WHERE type = ? AND node_id = ?`, string(GovernanceCouncilEmpty), nodeID); got != 1 {
		t.Errorf("expected council_empty once for live member, got %d", got)
	}
}

func TestAnswerInterimOffer_TransactionalAndGuardsNodeAndSuspension(t *testing.T) {
	t.Run("archived node returns ErrNoInterimOffer", func(t *testing.T) {
		db := sweepDB(t)
		n := NewNotifier(db)
		nodeID, u := emptiedPatch(t, db, n, "arch-offer", 400)
		if _, err := db.Exec(`UPDATE nodes SET status = 'archived' WHERE id = ?`, nodeID); err != nil {
			t.Fatal(err)
		}
		if err := AnswerInterimOffer(n, nodeID, u[0], true, ""); !errors.Is(err, ErrNoInterimOffer) {
			t.Errorf("got %v, want ErrNoInterimOffer", err)
		}
		if got := adminsOf(t, db, nodeID); got != 0 {
			t.Errorf("archived patch promoted %d admins, want 0", got)
		}
	})

	t.Run("suspended offeree cannot accept and passes offer on", func(t *testing.T) {
		db := sweepDB(t)
		n := NewNotifier(db)
		nodeID, u := emptiedPatch(t, db, n, "susp-offer", 400, 300, 200, 100)
		if _, err := db.Exec(`UPDATE users SET suspended_at = ? WHERE id = ?`, clock.Now(), u[0]); err != nil {
			t.Fatal(err)
		}
		if err := AnswerInterimOffer(n, nodeID, u[0], true, ""); !errors.Is(err, ErrNoLongerHere) {
			t.Errorf("got %v, want ErrNoLongerHere", err)
		}
		if got := adminsOf(t, db, nodeID); got != 0 {
			t.Errorf("suspended user became admin: %d", got)
		}
		if !openOffer(t, db, nodeID, u[3]) {
			t.Error("expected offer to pass on to fourth member")
		}
	})

	t.Run("failed makeAdmin rolls back offer settlement atomically", func(t *testing.T) {
		db := sweepDB(t)
		n := NewNotifier(db)
		nodeID, u := emptiedPatch(t, db, n, "tx-offer", 400)
		if _, err := db.Exec(`CREATE TRIGGER fail_promote BEFORE UPDATE OF role ON memberships BEGIN SELECT RAISE(ABORT, 'promote failed'); END;`); err != nil {
			t.Fatal(err)
		}
		if err := AnswerInterimOffer(n, nodeID, u[0], true, ""); err == nil {
			t.Fatal("expected error when makeAdmin fails")
		}
		if !openOffer(t, db, nodeID, u[0]) {
			t.Error("expected rolled-back offer to remain open")
		}
	})
}

func TestBulletin_ErrorHandlingDoesNotAdvanceCursorOrSpam(t *testing.T) {
	t.Run("query error leaves cursor untouched", func(t *testing.T) {
		db := bulletinDB(t)
		backdate(t, db, 40*24*time.Hour)
		before, _ := settings.Get(db, bulletinLastSentKey)

		// Force patchesJoinedBetween query to fail.
		if _, err := db.Exec(`DROP TABLE nodes`); err != nil {
			t.Fatal(err)
		}
		sendBulletin(NewNotifier(db))

		after, _ := settings.Get(db, bulletinLastSentKey)
		if after != before {
			t.Errorf("cursor advanced on query error: %q -> %q", before, after)
		}
	})

	t.Run("cursor write error returns before notifying", func(t *testing.T) {
		db := bulletinDB(t)
		addUser(t, db, "sub", "sub")
		subscribe(t, db, "sub", true)
		backdate(t, db, 40*24*time.Hour)
		addPatch(t, db, "p1", "Arrival", bulletinStamp(time.Now().UTC().Add(-2*24*time.Hour)))

		if _, err := db.Exec(`CREATE TRIGGER fail_settings_write BEFORE INSERT ON instance_settings BEGIN SELECT RAISE(ABORT, 'readonly'); END;`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TRIGGER fail_settings_upd BEFORE UPDATE ON instance_settings BEGIN SELECT RAISE(ABORT, 'readonly'); END;`); err != nil {
			t.Fatal(err)
		}

		sendBulletin(NewNotifier(db))

		if got := bulletins(t, db, "sub"); len(got) != 0 {
			t.Errorf("notified subscriber despite cursor write failure: %v", got)
		}
	})
}

func TestEmailSubject_NamesThePatchOnce(t *testing.T) {
	cases := []struct{ node, title, want string }{
		{"The Selvage", "Your membership in The Selvage was approved", "Your membership in The Selvage was approved"},
		{"The Selvage", "Your event was approved: Open mic", "[The Selvage] Your event was approved: Open mic"},
		{"", "A report needs review", "A report needs review"},
	}
	for _, c := range cases {
		if got := emailSubject(Event{NodeName: c.node, Title: c.title}); got != c.want {
			t.Errorf("subject for %q on %q = %q, want %q", c.title, c.node, got, c.want)
		}
	}
}
