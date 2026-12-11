package handler_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/handler"
)

// signedFollowRequest builds a Follow activity POST signed with privPEM, dated now.
func signedFollowRequest(t *testing.T, nodeID, remoteActor, keyID, privPEM string) *http.Request {
	return signedFollowRequestAt(t, nodeID, remoteActor, keyID, privPEM, time.Now())
}

// signedFollowRequestAt is like signedFollowRequest but stamps (and signs) a
// specific Date, so tests can exercise the skew window.
func signedFollowRequestAt(t *testing.T, nodeID, remoteActor, keyID, privPEM string, date time.Time) *http.Request {
	t.Helper()
	follow := map[string]interface{}{
		"@context": "https://www.w3.org/ns/activitystreams",
		"type":     "Follow",
		"actor":    remoteActor,
		"object":   fmt.Sprintf("https://%s/ap/nodes/%s", ap.GetDomain(), nodeID),
	}
	body, err := json.Marshal(follow)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	r := httptest.NewRequest("POST", "/ap/nodes/"+nodeID+"/inbox", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/activity+json")
	r.Header.Set("Date", date.UTC().Format(http.TimeFormat))
	sum := sha256.Sum256(body)
	r.Header.Set("Digest", "SHA-256="+base64.StdEncoding.EncodeToString(sum[:]))

	if keyID != "" && privPEM != "" {
		if err := ap.SignRequest(r, keyID, privPEM); err != nil {
			t.Fatalf("sign request: %v", err)
		}
	}
	return r
}

func TestAPNodeInbox_ValidSignatureAccepted(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "sigowner1", "member")
	nodeID := createTestNode(t, db, owner.ID, "Sig Patch", "sig-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	pub, priv, err := ap.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	remoteActor := "https://remote.example/ap/users/signed-user"
	keyID := remoteActor + "#main-key"

	// Stub the fetcher to return our generated public key for this actor.
	restore := ap.SetActorFetcher(func(_ context.Context, id string) (*ap.RemoteActor, error) {
		return &ap.RemoteActor{ID: remoteActor, Inbox: remoteActor + "/inbox", PublicKey: pub}, nil
	})
	defer func() { ap.SetActorFetcher(restore) }()

	r := signedFollowRequest(t, nodeID, remoteActor, keyID, priv)
	w := servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for valid signature, got %d: %s", w.Code, w.Body.String())
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM ap_followers WHERE local_actor_id = ? AND remote_actor_id = ?", nodeID, remoteActor).Scan(&count)
	if count != 1 {
		t.Errorf("expected follower recorded, got %d", count)
	}
}

func TestAPNodeInbox_UnsignedRejected(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "sigowner2", "member")
	nodeID := createTestNode(t, db, owner.ID, "Unsigned Patch", "unsigned-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	// No signature applied.
	r := signedFollowRequest(t, nodeID, "https://remote.example/ap/users/nobody", "", "")
	w := servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unsigned request, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPNodeInbox_StaleDateRejected(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "sigowner4", "member")
	nodeID := createTestNode(t, db, owner.ID, "Stale Patch", "stale-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	pub, priv, err := ap.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	remoteActor := "https://remote.example/ap/users/stale-user"
	keyID := remoteActor + "#main-key"

	restore := ap.SetActorFetcher(func(_ context.Context, id string) (*ap.RemoteActor, error) {
		return &ap.RemoteActor{ID: remoteActor, Inbox: remoteActor + "/inbox", PublicKey: pub}, nil
	})
	defer func() { ap.SetActorFetcher(restore) }()

	// Signature is valid, but the signed Date is well outside the skew window —
	// the shape of a replayed POST. It must be rejected.
	r := signedFollowRequestAt(t, nodeID, remoteActor, keyID, priv, time.Now().Add(-time.Hour))
	w := servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for stale Date, got %d: %s", w.Code, w.Body.String())
	}

	var count int
	db.QueryRow("SELECT COUNT(*) FROM ap_followers WHERE local_actor_id = ? AND remote_actor_id = ?", nodeID, remoteActor).Scan(&count)
	if count != 0 {
		t.Errorf("expected no follower recorded for stale request, got %d", count)
	}
}

func TestAPNodeInbox_WrongKeyRejected(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "sigowner3", "member")
	nodeID := createTestNode(t, db, owner.ID, "Wrongkey Patch", "wrongkey-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	// Sign with one key, but have the fetcher return a different public key.
	_, signingPriv, _ := ap.GenerateKeyPair()
	otherPub, _, _ := ap.GenerateKeyPair()

	remoteActor := "https://remote.example/ap/users/imposter"
	keyID := remoteActor + "#main-key"

	restore := ap.SetActorFetcher(func(_ context.Context, id string) (*ap.RemoteActor, error) {
		return &ap.RemoteActor{ID: remoteActor, PublicKey: otherPub}, nil
	})
	defer func() { ap.SetActorFetcher(restore) }()

	r := signedFollowRequest(t, nodeID, remoteActor, keyID, signingPriv)
	w := servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched key, got %d: %s", w.Code, w.Body.String())
	}
}

func signRawHeadersForTest(t *testing.T, req *http.Request, keyID, privPEM string, headers []string) {
	t.Helper()
	block, _ := pem.Decode([]byte(privPEM))
	if block == nil {
		t.Fatal("decode private key PEM")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		t.Fatalf("parse private key: %v", err)
	}
	var parts []string
	for _, h := range headers {
		switch h {
		case "(request-target)":
			parts = append(parts, fmt.Sprintf("(request-target): %s %s", strings.ToLower(req.Method), req.URL.RequestURI()))
		case "host":
			host := req.Host
			if host == "" {
				host = req.URL.Host
			}
			parts = append(parts, "host: "+host)
		default:
			parts = append(parts, fmt.Sprintf("%s: %s", h, req.Header.Get(h)))
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	req.Header.Set("Signature", fmt.Sprintf(`keyId="%s",algorithm="rsa-sha256",headers="%s",signature="%s"`,
		keyID, strings.Join(headers, " "), base64.StdEncoding.EncodeToString(sig)))
}

func TestAPNodeInbox_DigestOmittedTamperedAndCaseSensitive(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "sigdigestowner", "member")
	nodeID := createTestNode(t, db, owner.ID, "Digest Patch", "digest-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	pub, priv, err := ap.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	remoteActor := "https://remote.example/ap/users/digest-user"
	keyID := remoteActor + "#main-key"

	restore := ap.SetActorFetcher(func(_ context.Context, id string) (*ap.RemoteActor, error) {
		return &ap.RemoteActor{ID: remoteActor, Inbox: remoteActor + "/inbox", PublicKey: pub}, nil
	})
	defer func() { ap.SetActorFetcher(restore) }()

	follow, _ := json.Marshal(map[string]interface{}{
		"@context": "https://www.w3.org/ns/activitystreams",
		"type":     "Follow",
		"actor":    remoteActor,
		"object":   fmt.Sprintf("https://%s/ap/nodes/%s", ap.GetDomain(), nodeID),
	})

	// 1. Omitted Digest header (even when "digest" is named in headers="...") must return 401.
	r := httptest.NewRequest("POST", "/ap/nodes/"+nodeID+"/inbox", bytes.NewReader(follow))
	r.Header.Set("Content-Type", "application/activity+json")
	r.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	signRawHeadersForTest(t, r, keyID, priv, []string{"(request-target)", "host", "date", "digest"})
	w := servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("omitted Digest header: got %d, want 401", w.Code)
	}

	// 2. Tampered body with valid signature over original Digest must return 401.
	sum := sha256.Sum256(follow)
	b64 := base64.StdEncoding.EncodeToString(sum[:])
	tampered := append([]byte(nil), follow...)
	tampered = append(tampered, ' ')
	r = httptest.NewRequest("POST", "/ap/nodes/"+nodeID+"/inbox", bytes.NewReader(tampered))
	r.Header.Set("Content-Type", "application/activity+json")
	r.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	r.Header.Set("Digest", "SHA-256="+b64)
	if err := ap.SignRequest(r, keyID, priv); err != nil {
		t.Fatal(err)
	}
	w = servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("tampered body digest: got %d, want 401", w.Code)
	}

	// 3. Altered Base64 case must be rejected (Base64 is case-sensitive).
	flippedCase := strings.Map(func(ch rune) rune {
		switch {
		case ch >= 'a' && ch <= 'z':
			return ch - ('a' - 'A')
		case ch >= 'A' && ch <= 'Z':
			return ch + ('a' - 'A')
		default:
			return ch
		}
	}, b64)
	r = httptest.NewRequest("POST", "/ap/nodes/"+nodeID+"/inbox", bytes.NewReader(follow))
	r.Header.Set("Content-Type", "application/activity+json")
	r.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	r.Header.Set("Digest", "SHA-256="+flippedCase)
	if err := ap.SignRequest(r, keyID, priv); err != nil {
		t.Fatal(err)
	}
	w = servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-case base64 digest: got %d, want 401", w.Code)
	}

	// 4. Lowercase algorithm prefix "sha-256=" with exact Base64 is accepted.
	r = httptest.NewRequest("POST", "/ap/nodes/"+nodeID+"/inbox", bytes.NewReader(follow))
	r.Header.Set("Content-Type", "application/activity+json")
	r.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	r.Header.Set("Digest", "sha-256="+b64)
	if err := ap.SignRequest(r, keyID, priv); err != nil {
		t.Fatal(err)
	}
	w = servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("lowercase sha-256 prefix with exact base64: got %d, want 202: %s", w.Code, w.Body.String())
	}
}

func TestAPInboxes_FollowObjectMatchAndDeletedUser404(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")
	defer handler.SetRequireSignature(handler.SetRequireSignature(false))

	owner, _ := createTestUser(t, db, "objcheckowner", "member")
	deletedUser, _ := createTestUser(t, db, "deletedinboxuser", "member")
	if _, err := db.Exec("UPDATE users SET deleted_at = '2026-01-01T00:00:00Z' WHERE id = ?", deletedUser.ID); err != nil {
		t.Fatal(err)
	}

	nodeID := createTestNode(t, db, owner.ID, "Obj Check Patch", "obj-check-patch", "open")

	// Deleted user inbox must return 404.
	r := apInboxRequest(t, "POST", "/ap/users/"+deletedUser.ID+"/inbox", map[string]interface{}{
		"type":   "Follow",
		"actor":  "https://remote.example/ap/users/u1",
		"object": ap.UserAPID(ap.GetDomain(), deletedUser.ID),
	})
	w := servePublicMux(t, "POST", "/ap/users/{id}/inbox", handler.APUserInbox(db), r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("deleted user inbox: got %d, want 404", w.Code)
	}

	// Follow targeting a different node AP ID must be rejected (400).
	r = apInboxRequest(t, "POST", "/ap/nodes/"+nodeID+"/inbox", map[string]interface{}{
		"type":   "Follow",
		"actor":  "https://remote.example/ap/users/u1",
		"object": "https://test.example.com/ap/nodes/someone-else",
	})
	w = servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("node follow wrong object: got %d, want 400", w.Code)
	}

	// Follow targeting a different user AP ID must be rejected (400).
	r = apInboxRequest(t, "POST", "/ap/users/"+owner.ID+"/inbox", map[string]interface{}{
		"type":   "Follow",
		"actor":  "https://remote.example/ap/users/u1",
		"object": "https://test.example.com/ap/users/someone-else",
	})
	w = servePublicMux(t, "POST", "/ap/users/{id}/inbox", handler.APUserInbox(db), r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("user follow wrong object: got %d, want 400", w.Code)
	}
}
