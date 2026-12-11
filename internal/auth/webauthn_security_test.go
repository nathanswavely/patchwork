package auth

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

// encodeES256COSEKey encodes an ECDSA P-256 public key as a COSE_Key map for
// go-webauthn credential verification.
func encodeES256COSEKey(t *testing.T, pub *ecdsa.PublicKey) []byte {
	t.Helper()
	x := make([]byte, 32)
	y := make([]byte, 32)
	pub.X.FillBytes(x)
	pub.Y.FillBytes(y)
	// COSE key fields: 1=kty(EC2=2), 3=alg(ES256=-7), -1=crv(P-256=1), -2=x, -3=y.
	m := map[int]any{
		1:  2,
		3:  -7,
		-1: 1,
		-2: x,
		-3: y,
	}
	b, err := cbor.Marshal(m)
	if err != nil {
		t.Fatalf("cbor marshal COSE key: %v", err)
	}
	return b
}

// buildSignedAssertion constructs a valid WebAuthn assertion response for the
// given challenge, RP ID, origin, credential, userHandle, signCount, and flags.
func buildSignedAssertion(
	t *testing.T,
	priv *ecdsa.PrivateKey,
	credID []byte,
	userHandle []byte,
	challenge string,
	rpID string,
	origin string,
	signCount uint32,
	flags byte,
) *protocol.ParsedCredentialAssertionData {
	t.Helper()

	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.get",
		"challenge":   challenge,
		"origin":      origin,
		"crossOrigin": false,
	})
	if err != nil {
		t.Fatalf("marshal clientData: %v", err)
	}

	rpIDHash := sha256.Sum256([]byte(rpID))
	authData := make([]byte, 37)
	copy(authData[0:32], rpIDHash[:])
	authData[32] = flags
	binary.BigEndian.PutUint32(authData[33:37], signCount)

	clientDataHash := sha256.Sum256(clientData)
	signedPayload := append(append([]byte{}, authData...), clientDataHash[:]...)
	digest := sha256.Sum256(signedPayload)

	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("sign assertion: %v", err)
	}

	b64 := base64.RawURLEncoding.EncodeToString
	body, err := json.Marshal(map[string]any{
		"id":    b64(credID),
		"rawId": b64(credID),
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64(clientData),
			"authenticatorData": b64(authData),
			"signature":         b64(sig),
			"userHandle":        b64(userHandle),
		},
	})
	if err != nil {
		t.Fatalf("marshal assertion: %v", err)
	}

	parsed, err := protocol.ParseCredentialRequestResponseBody(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("parse assertion: %v", err)
	}
	return parsed
}

// TestSessionStoreTakeIsAtomicUnderConcurrency verifies Finding #13: a single
// stored WebAuthn challenge can be consumed by at most one concurrent caller.
func TestSessionStoreTakeIsAtomicUnderConcurrency(t *testing.T) {
	s := newTestStore(100)
	s.Set("login:once", &webauthn.SessionData{Challenge: "abc"})

	const workers = 32
	start := make(chan struct{})
	var wins atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			<-start
			if sd, ok := s.Take("login:once"); ok && sd != nil {
				wins.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := wins.Load(); got != 1 {
		t.Fatalf("Take succeeded %d times under concurrency, want exactly 1", got)
	}
}

// TestFinishLoginRejectsCloneWarning verifies Finding #13: a non-advancing
// non-zero signature counter (CloneWarning) must be rejected on login.
func TestFinishLoginRejectsCloneWarning(t *testing.T) {
	db := setupTestDB(t)
	svc := testWebAuthnService(t, db)
	user := makeWebAuthnUser(t, db, "clone-login")

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credID := []byte("cred-clone-login-1")
	cred := &webauthn.Credential{
		ID:              credID,
		PublicKey:       encodeES256COSEKey(t, &priv.PublicKey),
		AttestationType: "none",
		Authenticator:   webauthn.Authenticator{SignCount: 10},
	}
	if _, err := SaveCredential(db, user.ID, "Key", cred); err != nil {
		t.Fatalf("save cred: %v", err)
	}

	optJSON, err := svc.BeginLogin()
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	var opts struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(optJSON, &opts); err != nil {
		t.Fatal(err)
	}

	// UP (0x01) | UV (0x04) = 0x05; signCount 5 <= stored 10 triggers CloneWarning.
	resp := buildSignedAssertion(t, priv, credID, []byte(user.ID), opts.PublicKey.Challenge, "quilt.test", "https://quilt.test", 5, 0x05)
	if _, err := svc.FinishLogin(resp); !errors.Is(err, ErrClonedAuthenticator) {
		t.Fatalf("FinishLogin with CloneWarning returned err = %v, want ErrClonedAuthenticator", err)
	}
}

// TestFinishStepUpRejectsCloneWarningAndUpdatesBackupState verifies Finding #13
// on step-up: CloneWarning is rejected, and valid assertions persist both
// sign_count and backup_state.
func TestFinishStepUpRejectsCloneWarningAndUpdatesBackupState(t *testing.T) {
	db := setupTestDB(t)
	svc := testWebAuthnService(t, db)
	user := makeWebAuthnUser(t, db, "clone-stepup")

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credID := []byte("cred-clone-stepup-1")
	cred := &webauthn.Credential{
		ID:              credID,
		PublicKey:       encodeES256COSEKey(t, &priv.PublicKey),
		AttestationType: "none",
		Authenticator:   webauthn.Authenticator{SignCount: 10},
		Flags:           webauthn.CredentialFlags{BackupEligible: true, BackupState: false},
	}
	if _, err := SaveCredential(db, user.ID, "SyncedKey", cred); err != nil {
		t.Fatalf("save cred: %v", err)
	}

	beginChallenge := func() string {
		optJSON, err := svc.BeginStepUp(user)
		if err != nil {
			t.Fatalf("BeginStepUp: %v", err)
		}
		var opts struct {
			PublicKey struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		}
		if err := json.Unmarshal(optJSON, &opts); err != nil {
			t.Fatal(err)
		}
		return opts.PublicKey.Challenge
	}

	// 1. Cloned assertion (signCount 10 == stored 10) must be rejected.
	// Flags: UP(0x01) | UV(0x04) | BE(0x08) = 0x0d.
	cloned := buildSignedAssertion(t, priv, credID, []byte(user.ID), beginChallenge(), "quilt.test", "https://quilt.test", 10, 0x0d)
	if err := svc.FinishStepUp(user, cloned); !errors.Is(err, ErrClonedAuthenticator) {
		t.Fatalf("FinishStepUp with CloneWarning returned err = %v, want ErrClonedAuthenticator", err)
	}

	// 2. Valid advancing assertion (signCount 11 > 10, BS=1 => flags 0x1d)
	// must succeed and persist both sign_count and backup_state.
	valid := buildSignedAssertion(t, priv, credID, []byte(user.ID), beginChallenge(), "quilt.test", "https://quilt.test", 11, 0x1d)
	if err := svc.FinishStepUp(user, valid); err != nil {
		t.Fatalf("FinishStepUp valid assertion failed: %v", err)
	}

	var gotCount uint32
	var gotBackupState bool
	if err := db.QueryRow(`SELECT sign_count, backup_state FROM credentials WHERE credential_id = ?`, credID).Scan(&gotCount, &gotBackupState); err != nil {
		t.Fatalf("query credential: %v", err)
	}
	if gotCount != 11 {
		t.Errorf("sign_count = %d, want 11", gotCount)
	}
	if !gotBackupState {
		t.Errorf("backup_state = false, want true")
	}
}

// TestFinishLoginRejectsSuspendedUser verifies Finding #5 for passkey sign-in.
func TestFinishLoginRejectsSuspendedUser(t *testing.T) {
	db := setupTestDB(t)
	svc := testWebAuthnService(t, db)
	user := makeWebAuthnUser(t, db, "suspended-passkey")

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	credID := []byte("cred-suspended-1")
	cred := &webauthn.Credential{
		ID:              credID,
		PublicKey:       encodeES256COSEKey(t, &priv.PublicKey),
		AttestationType: "none",
		Authenticator:   webauthn.Authenticator{SignCount: 1},
	}
	if _, err := SaveCredential(db, user.ID, "Key", cred); err != nil {
		t.Fatalf("save cred: %v", err)
	}

	if _, err := db.Exec(`UPDATE users SET suspended_at = '2026-12-01T00:00:00.000Z' WHERE id = ?`, user.ID); err != nil {
		t.Fatal(err)
	}

	optJSON, err := svc.BeginLogin()
	if err != nil {
		t.Fatalf("BeginLogin: %v", err)
	}
	var opts struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(optJSON, &opts); err != nil {
		t.Fatal(err)
	}

	resp := buildSignedAssertion(t, priv, credID, []byte(user.ID), opts.PublicKey.Challenge, "quilt.test", "https://quilt.test", 2, 0x05)
	if _, err := svc.FinishLogin(resp); err == nil {
		t.Fatal("FinishLogin succeeded for a suspended account, want error")
	}
}
