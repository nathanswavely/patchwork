package handler_test

import (
	"encoding/binary"
	"hash/crc32"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// A patch may wear its logo
// (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md).

// testLogo is a square PNG: a red disc on a clear background, or on white
// when opaque is set.
func testLogo(t *testing.T, side int, opaque bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	c := side / 2
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			switch {
			case (x-c)*(x-c)+(y-c)*(y-c) < (side/3)*(side/3):
				img.SetNRGBA(x, y, color.NRGBA{200, 20, 40, 255})
			case opaque:
				img.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func putLogo(t *testing.T, db *database.DB, slug, token string, body map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("PUT", "/api/v1/nodes/"+slug+"/logo", body, token)
	return serveMux(t, db, "PUT", "/api/v1/nodes/{slug}/logo", handler.SetNodeLogo(db), r)
}

func putLogoPNG(t *testing.T, db *database.DB, slug, token string, raw []byte) *httptest.ResponseRecorder {
	t.Helper()
	return putLogo(t, db, slug, token, map[string]interface{}{"png": base64.StdEncoding.EncodeToString(raw)})
}

func getLogoImage(t *testing.T, db *database.DB, slug, query, token string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if token == "" {
		r = httptest.NewRequest("GET", "/api/v1/nodes/"+slug+"/logo"+query, nil)
	} else {
		r = authedRequest("GET", "/api/v1/nodes/"+slug+"/logo"+query, nil, token)
	}
	return serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}/logo", handler.GetNodeLogo(db), r)
}

type nodeLogo struct {
	URL    string `json:"url"`
	Status string `json:"status"`
}

// nodeLogoAs reads the patch as a caller and returns the logo they are
// handed, nil for none.
func nodeLogoAs(t *testing.T, db *database.DB, slug, token string) *nodeLogo {
	t.Helper()
	var r *http.Request
	if token == "" {
		r = httptest.NewRequest("GET", "/api/v1/nodes/"+slug, nil)
	} else {
		r = authedRequest("GET", "/api/v1/nodes/"+slug, nil, token)
	}
	w := serveOptionalMux(t, db, "GET", "/api/v1/nodes/{slug}", handler.GetNode(db), r)
	if w.Code != http.StatusOK {
		t.Fatalf("get node: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Node struct {
			Logo *nodeLogo `json:"logo"`
		} `json:"node"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Node.Logo
}

func decideLogo(t *testing.T, db *database.DB, nodeID, token, action string) *httptest.ResponseRecorder {
	t.Helper()
	var version string
	_ = db.QueryRow("SELECT version FROM node_logos WHERE node_id = ?", nodeID).Scan(&version)
	return decideLogoVersion(t, db, nodeID, token, action, version)
}

func decideLogoVersion(t *testing.T, db *database.DB, nodeID, token, action, version string) *httptest.ResponseRecorder {
	t.Helper()
	r := authedRequest("PATCH", "/api/v1/admin/logos/"+nodeID, map[string]interface{}{"action": action, "version": version}, token)
	return serveMux(t, db, "PATCH", "/api/v1/admin/logos/{nodeId}", handler.DecideLogo(db), r)
}

func logoPatchFixture(t *testing.T, db *database.DB) (nodeID, adminToken string) {
	t.Helper()
	admin, token := createTestUser(t, db, "logo-admin", "member")
	nodeID = createTestNode(t, db, admin.ID, "Print Co-op", "print-co-op", "open")
	createTestMembership(t, db, admin.ID, nodeID, "admin", "active")
	return nodeID, token
}

// A logo is shown to nobody outside the patch's admins until an instance
// admin approves it, on the patch payload and at the image's own address.
func TestALogoWaitsForReviewBeforeAnyoneElseSeesIt(t *testing.T) {
	db := setupTestDB(t)
	nodeID, adminToken := logoPatchFixture(t, db)
	member, memberToken := createTestUser(t, db, "logo-member", "member")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")
	_, stewardToken := createTestUser(t, db, "logo-steward", "admin")

	if w := putLogoPNG(t, db, "print-co-op", adminToken, testLogo(t, 128, false)); w.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}

	own := nodeLogoAs(t, db, "print-co-op", adminToken)
	if own == nil || own.Status != "pending" {
		t.Fatalf("the patch's admin should see a pending logo, got %+v", own)
	}
	for name, token := range map[string]string{"anonymous": "", "member": memberToken} {
		if got := nodeLogoAs(t, db, "print-co-op", token); got != nil {
			t.Errorf("%s was handed a pending logo: %+v", name, got)
		}
		if w := getLogoImage(t, db, "print-co-op", "", token); w.Code != http.StatusNotFound {
			t.Errorf("%s fetched a pending logo's image: %d", name, w.Code)
		}
	}
	// The steward sees it in the queue, at the queue's own address, and is
	// an outsider at the patch's.
	if w := getLogoImage(t, db, "print-co-op", "", stewardToken); w.Code != http.StatusNotFound {
		t.Errorf("an instance admin with no role fetched a pending logo at the patch's address: %d", w.Code)
	}
	var shown string
	if err := db.QueryRow("SELECT version FROM node_logos WHERE node_id = ?", nodeID).Scan(&shown); err != nil {
		t.Fatal(err)
	}
	r := authedRequest("GET", "/api/v1/admin/logos/"+nodeID+"/image?v="+shown, nil, stewardToken)
	if w := serveMux(t, db, "GET", "/api/v1/admin/logos/{nodeId}/image", handler.GetPendingLogoImage(db), r); w.Code != http.StatusOK {
		t.Fatalf("steward could not fetch the pending logo: %d", w.Code)
	} else if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("a pending logo must not be cached, got %q", cc)
	}

	if w := decideLogo(t, db, nodeID, stewardToken, "approve"); w.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}
	pub := nodeLogoAs(t, db, "print-co-op", "")
	if pub == nil || pub.Status != "approved" {
		t.Fatalf("an approved logo should be public, got %+v", pub)
	}
	w := getLogoImage(t, db, "print-co-op", strings.TrimPrefix(pub.URL, "/api/v1/nodes/print-co-op/logo"), "")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("public image: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	// Cached, and for a day at most: a logo taken down has to leave caches.
	if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=86400" {
		t.Errorf("an approved logo is cached for a day, got %q", cc)
	}

	// A new picture is a new review.
	if w := putLogoPNG(t, db, "print-co-op", adminToken, testLogo(t, 64, true)); w.Code != http.StatusOK {
		t.Fatalf("replace: %d %s", w.Code, w.Body.String())
	}
	if got := nodeLogoAs(t, db, "print-co-op", ""); got != nil {
		t.Fatalf("a replaced logo is pending again and public to nobody, got %+v", got)
	}
	if got := nodeLogoAs(t, db, "print-co-op", adminToken); got == nil || got.Status != "pending" {
		t.Fatalf("a replaced logo waits again, got %+v", got)
	}

	// Removing takes the bytes with it.
	if w := decideLogo(t, db, nodeID, stewardToken, "remove"); w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM node_logos").Scan(&n); err != nil || n != 0 {
		t.Fatalf("a removed logo should leave no row, got %d (%v)", n, err)
	}
}

// Only the patch's own admins set or remove its logo, and only on an active
// patch. An instance admin with no role there is an outsider.
func TestOnlyAPatchsOwnAdminsChangeItsLogo(t *testing.T) {
	db := setupTestDB(t)
	nodeID, adminToken := logoPatchFixture(t, db)
	member, memberToken := createTestUser(t, db, "logo-member", "member")
	createTestMembership(t, db, member.ID, nodeID, "member", "active")
	_, stewardToken := createTestUser(t, db, "logo-steward", "admin")
	_, strangerToken := createTestUser(t, db, "logo-stranger", "member")
	logo := testLogo(t, 128, false)

	for name, token := range map[string]string{"member": memberToken, "instance admin": stewardToken, "stranger": strangerToken} {
		if w := putLogoPNG(t, db, "print-co-op", token, logo); w.Code != http.StatusForbidden {
			t.Errorf("%s set a logo: %d", name, w.Code)
		}
		r := authedRequest("DELETE", "/api/v1/nodes/print-co-op/logo", nil, token)
		if w := serveMux(t, db, "DELETE", "/api/v1/nodes/{slug}/logo", handler.DeleteNodeLogo(db), r); w.Code != http.StatusForbidden {
			t.Errorf("%s removed a logo: %d", name, w.Code)
		}
	}

	if _, err := db.Exec("UPDATE nodes SET status = 'unclaimed' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	if w := putLogoPNG(t, db, "print-co-op", adminToken, logo); w.Code != http.StatusConflict {
		t.Errorf("an unclaimed patch took a logo: %d", w.Code)
	}
}

// What the instance keeps is small and is only ever what it encoded itself.
func TestALogoIsHeldToItsLimitsAndStoredReencoded(t *testing.T) {
	db := setupTestDB(t)
	_, adminToken := logoPatchFixture(t, db)

	wide := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	var wideBuf bytes.Buffer
	if err := png.Encode(&wideBuf, wide); err != nil {
		t.Fatal(err)
	}
	// Noise does not compress: 256 square of it is far over the cap.
	noisy := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	rand.New(rand.NewSource(1)).Read(noisy.Pix)
	for i := 3; i < len(noisy.Pix); i += 4 {
		noisy.Pix[i] = 255
	}
	var noisyBuf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&noisyBuf, noisy); err != nil {
		t.Fatal(err)
	}

	refused := map[string][]byte{
		"not a PNG":      []byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>"),
		"not square":     wideBuf.Bytes(),
		"too large":      testLogo(t, 512, false),
		"too small":      testLogo(t, 16, false),
		"too many bytes": noisyBuf.Bytes(),
	}
	for name, raw := range refused {
		if w := putLogoPNG(t, db, "print-co-op", adminToken, raw); w.Code != http.StatusBadRequest {
			t.Errorf("%s was accepted: %d %s", name, w.Code, w.Body.String())
		}
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM node_logos").Scan(&n); err != nil || n != 0 {
		t.Fatalf("a refused upload stored something: %d (%v)", n, err)
	}

	// A text chunk and bytes after the image's end: neither survives.
	raw := testLogo(t, 128, false)
	iend := bytes.LastIndex(raw, []byte("IEND")) - 4
	chunk := []byte("tEXtkey\x00secret!")
	text := binary.BigEndian.AppendUint32(nil, uint32(len(chunk)-4))
	text = append(text, chunk...)
	text = binary.BigEndian.AppendUint32(text, crc32.ChecksumIEEE(chunk))
	tampered := append(append(append([]byte{}, raw[:iend]...), text...), raw[iend:]...)
	tampered = append(tampered, []byte("<script>trailing</script>")...)
	if w := putLogoPNG(t, db, "print-co-op", adminToken, tampered); w.Code != http.StatusOK {
		t.Fatalf("upload with a text chunk and trailing bytes: %d %s", w.Code, w.Body.String())
	}
	var stored []byte
	if err := db.QueryRow("SELECT png FROM node_logos").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte("secret")) || bytes.Contains(stored, []byte("trailing")) {
		t.Fatal("the stored logo carries bytes the server did not write")
	}
	if len(stored) > 64<<10 {
		t.Fatalf("stored logo is %d bytes, over the cap", len(stored))
	}
}

// A steward decides about the picture they were shown. One uploaded since
// is not approved or removed by a decision made about the one before it.
func TestADecisionIsAboutThePictureThatWasShown(t *testing.T) {
	db := setupTestDB(t)
	nodeID, adminToken := logoPatchFixture(t, db)
	_, stewardToken := createTestUser(t, db, "logo-steward", "admin")

	if w := putLogoPNG(t, db, "print-co-op", adminToken, testLogo(t, 128, false)); w.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	var shown string
	if err := db.QueryRow("SELECT version FROM node_logos WHERE node_id = ?", nodeID).Scan(&shown); err != nil {
		t.Fatal(err)
	}
	if w := putLogoPNG(t, db, "print-co-op", adminToken, testLogo(t, 64, true)); w.Code != http.StatusOK {
		t.Fatalf("replacement: %d %s", w.Code, w.Body.String())
	}
	for _, action := range []string{"approve", "remove"} {
		if w := decideLogoVersion(t, db, nodeID, stewardToken, action, shown); w.Code != http.StatusConflict {
			t.Errorf("%s of a replaced picture: %d %s", action, w.Code, w.Body.String())
		}
	}
	if w := decideLogoVersion(t, db, nodeID, stewardToken, "approve", ""); w.Code != http.StatusConflict {
		t.Errorf("approve naming no picture: %d %s", w.Code, w.Body.String())
	}
	var status string
	if err := db.QueryRow("SELECT status FROM node_logos WHERE node_id = ?", nodeID).Scan(&status); err != nil || status != "pending" {
		t.Fatalf("the replacement should still be waiting, got %q (%v)", status, err)
	}

	// An archived patch shows no logo, though the row is kept.
	if w := decideLogo(t, db, nodeID, stewardToken, "approve"); w.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", w.Code, w.Body.String())
	}
	if _, err := db.Exec("UPDATE nodes SET status = 'archived' WHERE id = ?", nodeID); err != nil {
		t.Fatal(err)
	}
	if w := getLogoImage(t, db, "print-co-op", "", ""); w.Code != http.StatusNotFound {
		t.Errorf("an archived patch's logo was served: %d", w.Code)
	}
}
