package handler_test

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A title is a label and never a power (GitHub issue 551).

func patchTitle(t *testing.T, db *database.DB, slug, userID, token, title string) int {
	t.Helper()
	r := authedRequest("PATCH", "/api/v1/nodes/"+slug+"/members/"+userID, map[string]string{"title": title}, token)
	return serveMux(t, db, "PATCH", "/api/v1/nodes/{slug}/members/{userId}", handler.UpdateMember(db), r).Code
}

func TestTitle_SetByAdminsShownWhereTheMembershipIs(t *testing.T) {
	db := setupTestDB(t)
	tellingPeople(t, db)
	owner, ownerTok := createTestUser(t, db, "ttowner", "member")
	sam, samTok := createTestUser(t, db, "ttsam", "member")
	other, otherTok := createTestUser(t, db, "ttother", "member")
	_, stewardTok := createTestUser(t, db, "ttsteward", "admin")
	node := createTestNode(t, db, owner.ID, "Titled", "tt-node", "open")
	mustExec(t, db, "UPDATE nodes SET public_member_list = 'everyone' WHERE id = ?", node)
	createTestMembership(t, db, owner.ID, node, "admin", "active")
	mem := createTestMembership(t, db, sam.ID, node, "member", "active")
	createTestMembership(t, db, other.ID, node, "member", "active")

	// Who may write one.
	for _, c := range []struct {
		why, token, title string
		want              int
	}{
		{"a member titling a member", otherTok, "Treasurer", http.StatusForbidden},
		{"the holder titling themselves", samTok, "Treasurer", http.StatusForbidden},
		{"an instance admin with no role here", stewardTok, "Treasurer", http.StatusForbidden},
		{"a role word", ownerTok, "Admin", http.StatusBadRequest},
		{"too long", ownerTok, strings.Repeat("a", 41), http.StatusBadRequest},
		{"a patch admin", ownerTok, "  Treasurer ", http.StatusOK},
	} {
		if got := patchTitle(t, db, "tt-node", sam.ID, c.token, c.title); got != c.want {
			t.Errorf("%s: got %d, want %d", c.why, got, c.want)
		}
	}
	if title, body, _ := noticeFor(t, db, sam.ID, "membership.title_set"); !strings.Contains(title, "Titled") || !strings.Contains(body, "Treasurer") {
		t.Errorf("the holder was told %q / %q", title, body)
	}

	listTitle := func(token string) (string, bool) {
		r := authedRequest("GET", "/api/v1/nodes/tt-node/members", nil, token)
		w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}/members", handler.ListMembers(db), r)
		items, _ := decodeJSON(t, w)["items"].([]interface{})
		for _, it := range items {
			m := it.(map[string]interface{})
			if m["username"] == "ttsam" {
				title, _ := m["title"].(string)
				return title, true
			}
		}
		return "", false
	}
	profileTitle := func() (string, bool) {
		r := authedRequest("GET", "/api/v1/users/ttsam", nil, "")
		w := servePublicMux(t, "GET", "/api/v1/users/{username}", handler.GetUserProfile(db), r)
		ms, _ := decodeJSON(t, w)["memberships"].([]interface{})
		for _, it := range ms {
			m := it.(map[string]interface{})
			if m["node_slug"] == "tt-node" {
				title, _ := m["title"].(string)
				return title, true
			}
		}
		return "", false
	}

	// On the list and on the profile, to anyone the membership is shown to.
	if title, ok := listTitle(""); !ok || title != "Treasurer" {
		t.Errorf("public member list: title %q, listed %v", title, ok)
	}
	if title, ok := profileTitle(); !ok || title != "Treasurer" {
		t.Errorf("profile: title %q, listed %v", title, ok)
	}

	// A hidden membership shows neither itself nor its title outside the
	// room, and still shows both inside it (docs/adr/006).
	mustExec(t, db, "UPDATE memberships SET visible = 0 WHERE id = ?", mem)
	if _, ok := listTitle(""); ok {
		t.Error("a hidden member is on the public list")
	}
	if _, ok := profileTitle(); ok {
		t.Error("a hidden membership is on the profile")
	}
	if title, ok := listTitle(ownerTok); !ok || title != "Treasurer" {
		t.Errorf("inside the room: title %q, listed %v", title, ok)
	}
	mustExec(t, db, "UPDATE memberships SET visible = 1 WHERE id = ?", mem)

	// A patch that publishes no member list publishes no titles on it
	// (docs/adr/095).
	mustExec(t, db, "UPDATE nodes SET public_member_list = 'nobody' WHERE id = ?", node)
	if _, ok := listTitle(""); ok {
		t.Error("a withheld roster still lists a titled member")
	}

	// It grants nothing: the titled member is refused what an admin may do.
	if got := patchTitle(t, db, "tt-node", other.ID, samTok, "Booking"); got != http.StatusForbidden {
		t.Errorf("a titled member acting as an admin: got %d, want 403", got)
	}

	// The holder removes their own and cannot write one.
	own := func(title string) int {
		r := authedRequest("PATCH", "/api/v1/users/me/memberships/"+node, map[string]string{"title": title}, samTok)
		return serveMux(t, db, "PATCH", "/api/v1/users/me/memberships/{nodeId}", handler.UpdateMyMembership(db), r).Code
	}
	if got := own("President"); got != http.StatusForbidden {
		t.Errorf("the holder setting their own title: got %d, want 403", got)
	}
	if got := own(""); got != http.StatusOK {
		t.Errorf("the holder removing their title: got %d", got)
	}
	if title, _ := listTitle(ownerTok); title != "" {
		t.Errorf("the title survived its holder removing it: %q", title)
	}

	// And it ends with the membership. The holder's removal stands until
	// they allow a title again (TestTitle_AHoldersRemovalSticks).
	ar := authedRequest("PATCH", "/api/v1/users/me/memberships/"+node, map[string]bool{"allow_title": true}, samTok)
	if got := serveMux(t, db, "PATCH", "/api/v1/users/me/memberships/{nodeId}", handler.UpdateMyMembership(db), ar).Code; got != http.StatusOK {
		t.Fatalf("allowing a title again: %d", got)
	}
	if got := patchTitle(t, db, "tt-node", sam.ID, ownerTok, "Treasurer"); got != http.StatusOK {
		t.Fatalf("giving the title back once allowed: %d", got)
	}
	mustExec(t, db, "UPDATE memberships SET status = 'left' WHERE id = ?", mem)
	var kept int
	scanOne(t, db, &kept, "SELECT COUNT(*) FROM memberships WHERE id = ? AND title_label IS NOT NULL", mem)
	if kept != 0 {
		t.Error("a title stayed on a membership that ended")
	}
}

func TestSeatTitle_BelongsToTheChair(t *testing.T) {
	db := setupTestDB(t)
	admin, adminTok := createTestUser(t, db, "stadmin", "member")
	member, memberTok := createTestUser(t, db, "stmember", "member")
	node := electedNode(t, db, admin.ID, "Chairs", "st-node", 0, 12)
	createTestMembership(t, db, admin.ID, node, "admin", "active")
	createTestMembership(t, db, member.ID, node, "member", "active")
	seat := makeVacantSeat(t, db, node, "2099-01-01")
	mustExec(t, db, "UPDATE seats SET holder_id = ? WHERE id = ?", admin.ID, seat)

	put := func(token, title string) int {
		r := authedRequest("PUT", "/api/v1/nodes/st-node/seats/"+seat+"/title", map[string]string{"title": title}, token)
		return serveMux(t, db, "PUT", "/api/v1/nodes/{slug}/seats/{id}/title", handler.SetSeatTitle(db), r).Code
	}
	if got := put(memberTok, "Treasurer"); got != http.StatusForbidden {
		t.Errorf("a member titling a seat: got %d, want 403", got)
	}
	if got := put(adminTok, "member"); got != http.StatusBadRequest {
		t.Errorf("a role word on a seat: got %d, want 400", got)
	}
	if got := put(adminTok, "Treasurer"); got != http.StatusOK {
		t.Fatalf("an admin titling a seat: got %d", got)
	}

	seatTitle := func() string {
		r := authedRequest("GET", "/api/v1/nodes/st-node/governance/overview", nil, "")
		w := servePublicMux(t, "GET", "/api/v1/nodes/{slug}/governance/overview", handler.GovernanceOverview(db), r)
		seats, _ := decodeJSON(t, w)["seats"].([]interface{})
		for _, it := range seats {
			s := it.(map[string]interface{})
			if s["id"] == seat {
				title, _ := s["title"].(string)
				return title
			}
		}
		t.Fatal("the seat is not on the overview")
		return ""
	}
	if got := seatTitle(); got != "Treasurer" {
		t.Errorf("the council shows %q", got)
	}
	// The chair keeps it when its holder goes.
	mustExec(t, db, "UPDATE seats SET holder_id = NULL WHERE id = ?", seat)
	if got := seatTitle(); got != "Treasurer" {
		t.Errorf("a vacant chair lost its title: %q", got)
	}
}

// The moderator role was removed and stays removed. A title that code ever
// decides by is that role coming back, so this test reads the source and
// fails on the three ways it could: the column read somewhere new, the
// column compared in SQL, or a value read from it used in a Go condition.
func TestNoHandlerBranchesOnATitle(t *testing.T) {
	// Every file allowed to name the column at all, and why.
	allowed := map[string]string{
		"internal/handler/titles.go":           "the two writes",
		"internal/handler/members_list.go":     "the member list reads it into the payload",
		"internal/handler/my_memberships.go":   "My Patches reads it into the payload",
		"internal/handler/users.go":            "the profile reads it; the holder clears their own",
		"internal/handler/seats.go":            "the council reads it into the payload",
		"internal/handler/personal_export.go":  "the person's own export",
		"internal/seamrip/tables_people.go":    "a membership's travels with its row",
		"internal/seamrip/tables_decisions.go": "a seat's travels with its row",
	}
	root := filepath.Join("..", "..")

	// A comparison, a filter, a join or a sort on the column. `SET
	// title_label = ...` is the write and is taken out first.
	write := regexp.MustCompile(`SET title_label = (NULLIF\(\?, ''\)|NULL)`)
	compared := regexp.MustCompile(`(?i)title_label\s*(=|<>|!=|<|>|\bLIKE\b|\bIN\b|\bIS\b|\bBETWEEN\b|\bCOLLATE\b)|\b(WHERE|AND|OR|ON|BY|WHEN|HAVING|NOT)\s+\(?[\w.]*title_label`)
	// A Go condition that mentions a title. What a request sent (req.Title)
	// and a Scan destination (&x.Title) are not reads of a stored title.
	condition := regexp.MustCompile(`^\s*(if|switch|case|for|\}\s*else\s+if)\b`)
	notARead := regexp.MustCompile(`req\.Title|&\w+\.Title`)
	mentionsTitle := regexp.MustCompile(`\.Title\b|\btitle\b`)

	seen := map[string]bool{}
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
			if !strings.Contains(string(src), "title_label") {
				return nil
			}
			seen[rel] = true
			if _, ok := allowed[rel]; !ok {
				t.Errorf("%s reads a title (title_label). A title is display only: if this is a new place it is shown, add the file here with the reason; if it decides anything, it must not", rel)
				return nil
			}
			for i, line := range strings.Split(string(src), "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "//") {
					continue
				}
				if strings.Contains(line, "title_label") {
					if compared.MatchString(write.ReplaceAllString(line, "")) {
						t.Errorf("%s:%d compares, filters or sorts on a title in SQL:\n\t%s", rel, i+1, strings.TrimSpace(line))
					}
				}
				if !strings.HasPrefix(rel, "internal/seamrip/tables_") && condition.MatchString(line) &&
					mentionsTitle.MatchString(notARead.ReplaceAllString(line, "")) {
					t.Errorf("%s:%d decides something by a title:\n\t%s", rel, i+1, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for rel := range allowed {
		if !seen[rel] {
			t.Errorf("%s is allowed to read a title and no longer does; take it off the list", rel)
		}
	}
	// The middleware never sees one: no gate reads a title.
	mw, _ := filepath.Glob(filepath.Join(root, "internal", "middleware", "*.go"))
	if len(mw) == 0 {
		t.Fatal("found no middleware to check")
	}
}
