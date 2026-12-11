package handler_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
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
	if err := db.QueryRow("SELECT COUNT(*) FROM ap_followers WHERE local_actor_id = ? AND remote_actor_id = ?", nodeID, remoteActor).Scan(&count); err != nil {
		t.Fatal(err)
	}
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
	if err := db.QueryRow("SELECT COUNT(*) FROM ap_followers WHERE local_actor_id = ? AND remote_actor_id = ?", nodeID, remoteActor).Scan(&count); err != nil {
		t.Fatal(err)
	}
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

// signedActivityRequest builds a POST to targetPath with activity as JSON body,
// stamped with Date and SHA-256 Digest, and signed with keyID/privPEM when non-empty.
func signedActivityRequest(t *testing.T, targetPath string, activity map[string]interface{}, keyID, privPEM string) *http.Request {
	t.Helper()
	body, err := json.Marshal(activity)
	if err != nil {
		t.Fatalf("marshal activity: %v", err)
	}
	r := httptest.NewRequest("POST", targetPath, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/activity+json")
	r.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	sum := sha256.Sum256(body)
	r.Header.Set("Digest", "SHA-256="+base64.StdEncoding.EncodeToString(sum[:]))

	if keyID != "" && privPEM != "" {
		if err := ap.SignRequest(r, keyID, privPEM); err != nil {
			t.Fatalf("sign request: %v", err)
		}
	}
	return r
}

func TestAPNodeInbox_ActorMismatchRejectedWithNoSideEffects(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "sigowner_mismatch", "member")
	nodeID := createTestNode(t, db, owner.ID, "Mismatch Patch", "mismatch-patch", "open")
	createTestMembership(t, db, owner.ID, nodeID, "admin", "active")

	attackerPub, attackerPriv, err := ap.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	attackerActor := "https://attacker.example/ap/users/mallory"
	victimActor := "https://victim.example/ap/users/alice"

	restore := ap.SetActorFetcher(func(_ context.Context, id string) (*ap.RemoteActor, error) {
		return &ap.RemoteActor{ID: id, Inbox: id + "/inbox", PublicKey: attackerPub}, nil
	})
	defer func() { ap.SetActorFetcher(restore) }()

	// Signed validly by attackerActor, but claims actor=victimActor in the activity body.
	r := signedFollowRequest(t, nodeID, victimActor, attackerActor+"#main-key", attackerPriv)
	w := servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for actor mismatch on node inbox, got %d: %s", w.Code, w.Body.String())
	}
	var followers, queued int
	if err := db.QueryRow("SELECT COUNT(*) FROM ap_followers").Scan(&followers); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM ap_outbox_queue").Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if followers != 0 || queued != 0 {
		t.Errorf("expected zero DB side effects, got ap_followers=%d ap_outbox_queue=%d", followers, queued)
	}
}

func TestAPUserInbox_UnsignedAndActorMismatchRejected(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	targetUser, _ := createTestUser(t, db, "userinbox_target", "member")
	attackerPub, attackerPriv, err := ap.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	attackerActor := "https://attacker.example/ap/users/mallory"
	victimActor := "https://victim.example/ap/users/alice"

	restore := ap.SetActorFetcher(func(_ context.Context, id string) (*ap.RemoteActor, error) {
		return &ap.RemoteActor{ID: id, Inbox: id + "/inbox", PublicKey: attackerPub}, nil
	})
	defer func() { ap.SetActorFetcher(restore) }()

	follow := map[string]interface{}{
		"@context": "https://www.w3.org/ns/activitystreams",
		"type":     "Follow",
		"actor":    victimActor,
		"object":   fmt.Sprintf("https://%s/ap/users/%s", ap.GetDomain(), targetUser.ID),
	}

	t.Run("unsigned", func(t *testing.T) {
		r := signedActivityRequest(t, "/ap/users/"+targetUser.ID+"/inbox", follow, "", "")
		w := servePublicMux(t, "POST", "/ap/users/{id}/inbox", handler.APUserInbox(db), r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unsigned user inbox POST, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("actor mismatch", func(t *testing.T) {
		r := signedActivityRequest(t, "/ap/users/"+targetUser.ID+"/inbox", follow, attackerActor+"#main-key", attackerPriv)
		w := servePublicMux(t, "POST", "/ap/users/{id}/inbox", handler.APUserInbox(db), r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for actor mismatch on user inbox, got %d: %s", w.Code, w.Body.String())
		}
	})

	var followers, queued int
	if err := db.QueryRow("SELECT COUNT(*) FROM ap_followers").Scan(&followers); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM ap_outbox_queue").Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if followers != 0 || queued != 0 {
		t.Errorf("expected zero DB side effects on user inbox, got ap_followers=%d ap_outbox_queue=%d", followers, queued)
	}
}

func TestAPInstanceInbox_UnsignedAndActorMismatchRejected(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	follower, _ := createTestUser(t, db, "instinbox_follower", "member")
	victimPatch := "https://other.example/ap/nodes/real-patch"
	if _, err := db.Exec(
		`INSERT INTO remote_follows (id, user_id, quilt_url, node_ap_id, node_slug, node_name)
		 VALUES (?, ?, 'https://other.example', ?, 'real-patch', 'Real Patch')`,
		auth.NewUUIDv7(), follower.ID, victimPatch,
	); err != nil {
		t.Fatalf("seed remote_follows: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO ap_following (id, remote_actor_id, remote_inbox, accepted) VALUES (?, ?, ?, 0)`,
		auth.NewUUIDv7(), victimPatch, victimPatch+"/inbox",
	); err != nil {
		t.Fatalf("seed ap_following: %v", err)
	}

	attackerPub, attackerPriv, err := ap.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	attackerActor := "https://attacker.example/ap/users/mallory"

	restore := ap.SetActorFetcher(func(_ context.Context, id string) (*ap.RemoteActor, error) {
		return &ap.RemoteActor{ID: id, Inbox: id + "/inbox", PublicKey: attackerPub}, nil
	})
	defer func() { ap.SetActorFetcher(restore) }()

	forgedCreate := map[string]interface{}{
		"@context": "https://www.w3.org/ns/activitystreams",
		"type":     "Create",
		"actor":    victimPatch,
		"object": map[string]interface{}{
			"type": "Event",
			"id":   "https://other.example/ap/events/forged-1",
			"name": "Forged Event",
		},
	}

	t.Run("unsigned", func(t *testing.T) {
		r := signedActivityRequest(t, "/ap/instance/inbox", forgedCreate, "", "")
		w := servePublicMux(t, "POST", "/ap/instance/inbox", handler.APInstanceInbox(db), r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unsigned instance inbox POST, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("actor mismatch", func(t *testing.T) {
		r := signedActivityRequest(t, "/ap/instance/inbox", forgedCreate, attackerActor+"#main-key", attackerPriv)
		w := servePublicMux(t, "POST", "/ap/instance/inbox", handler.APInstanceInbox(db), r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for actor mismatch on instance inbox, got %d: %s", w.Code, w.Body.String())
		}
	})

	var notifCount, accepted int
	if err := db.QueryRow("SELECT COUNT(*) FROM notifications WHERE user_id = ?", follower.ID).Scan(&notifCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT accepted FROM ap_following WHERE remote_actor_id = ?", victimPatch).Scan(&accepted); err != nil {
		t.Fatal(err)
	}
	if notifCount != 0 || accepted != 0 {
		t.Errorf("expected zero DB side effects on instance inbox, got notifications=%d accepted=%d", notifCount, accepted)
	}
}

func TestAPNodeInbox_TamperedBodyDigestRejected(t *testing.T) {
	db := setupTestDB(t)
	ap.SetDomain("test.example.com")
	defer ap.SetDomain("")

	owner, _ := createTestUser(t, db, "sigowner_digest", "member")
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

	// Build a validly signed request (Digest + Signature cover the original body),
	// then swap the body for a different payload carrying the SAME actor so only
	// the body-digest verification in verifyInbound can catch the tampering.
	r := signedFollowRequest(t, nodeID, remoteActor, keyID, priv)
	tampered, err := json.Marshal(map[string]interface{}{
		"@context": "https://www.w3.org/ns/activitystreams",
		"type":     "Follow",
		"actor":    remoteActor,
		"object":   fmt.Sprintf("https://%s/ap/nodes/%s", ap.GetDomain(), nodeID),
		"summary":  "tampered after signing",
	})
	if err != nil {
		t.Fatalf("marshal tampered body: %v", err)
	}
	r.Body = io.NopCloser(bytes.NewReader(tampered))
	r.ContentLength = int64(len(tampered))

	w := servePublicMux(t, "POST", "/ap/nodes/{id}/inbox", handler.APNodeInbox(db), r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tampered body against signed Digest, got %d: %s", w.Code, w.Body.String())
	}

	var followers int
	if err := db.QueryRow("SELECT COUNT(*) FROM ap_followers WHERE local_actor_id = ?", nodeID).Scan(&followers); err != nil {
		t.Fatal(err)
	}
	if followers != 0 {
		t.Errorf("expected zero followers after tampered body, got %d", followers)
	}
}
