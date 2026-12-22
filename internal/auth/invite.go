package auth

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// GenerateInviteLink creates an invite link and stores its SHA-256 hash.
// Returns the raw token (to be shared).
func GenerateInviteLink(db *database.DB, createdBy string, maxUses int, expiresAt *time.Time) (string, error) {
	rawToken, err := generateToken()
	if err != nil {
		return "", err
	}

	hash := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(hash[:])

	id := NewUUIDv7()
	if maxUses <= 0 {
		maxUses = 1
	}

	var expStr *string
	if expiresAt != nil {
		s := clock.Format(*expiresAt)
		expStr = &s
	}

	_, err = db.Exec(
		`INSERT INTO invite_links (id, created_by, token, max_uses, expires_at) VALUES (?, ?, ?, ?, ?)`,
		id, createdBy, tokenHash, maxUses, expStr,
	)
	if err != nil {
		return "", fmt.Errorf("insert invite link: %w", err)
	}

	return rawToken, nil
}

// ValidateInviteLink checks whether a raw invite token is redeemable
// (exists, not expired, uses remaining) without consuming a use.
func ValidateInviteLink(db *database.DB, rawToken string) error {
	hash := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(hash[:])

	var maxUses, useCount int
	var expiresAt sql.NullString
	err := db.QueryRow(
		`SELECT max_uses, use_count, expires_at FROM invite_links WHERE token = ?`,
		tokenHash,
	).Scan(&maxUses, &useCount, &expiresAt)
	if err == sql.ErrNoRows {
		return fmt.Errorf("invalid invite token")
	}
	if err != nil {
		return fmt.Errorf("query invite: %w", err)
	}

	if expiresAt.Valid {
		exp, err := clock.Parse(expiresAt.String)
		if err == nil && time.Now().After(exp) {
			return fmt.Errorf("invite link has expired")
		}
	}

	if useCount >= maxUses {
		return fmt.Errorf("invite link has reached maximum uses")
	}

	return nil
}

// RedeemInviteLink validates a raw invite token, creates a user, and increments the use count.
//
// email may be empty only on an instance with no SMTP, where nothing could be
// sent to it anyway; the handler enforces that. Where it is present it is the
// account's floor — the one way back in that survives a lost or never-enrolled
// passkey (docs/adr/071).
func RedeemInviteLink(db *database.DB, rawToken, username, displayName, email string) (*model.User, error) {
	hash := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(hash[:])

	tx, err := db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	var id string
	var maxUses, useCount int
	var expiresAt sql.NullString

	err = tx.QueryRow(
		`SELECT id, max_uses, use_count, expires_at FROM invite_links WHERE token = ?`,
		tokenHash,
	).Scan(&id, &maxUses, &useCount, &expiresAt)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("invalid invite token")
	}
	if err != nil {
		return nil, fmt.Errorf("query invite: %w", err)
	}

	// Check expiry.
	if expiresAt.Valid {
		exp, err := clock.Parse(expiresAt.String)
		if err == nil && time.Now().After(exp) {
			return nil, fmt.Errorf("invite link has expired")
		}
	}

	// Check uses.
	if useCount >= maxUses {
		return nil, fmt.Errorf("invite link has reached maximum uses")
	}

	// Create user. Username is chosen by the person and validated here
	// (docs/adr/013): normalized, format-checked, reserved-word-checked,
	// and confirmed available — a friendly error, not a UNIQUE violation.
	username, err = PrepareUsername(tx, username)
	if err != nil {
		return nil, err
	}

	// An address already on another account is a person who has been here
	// before. Caught ahead of the INSERT so it reads as advice rather than a
	// UNIQUE violation.
	if email != "" {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE email = ?`, email).Scan(&n); err != nil {
			return nil, fmt.Errorf("check email: %w", err)
		}
		if n > 0 {
			return nil, fmt.Errorf("an account with this email already exists — sign in instead")
		}
	}

	userID := NewUUIDv7()
	now := clock.Now()
	if displayName == "" {
		displayName = username
	}
	role := roleForNewUser(tx)

	// NULL, not "": email is UNIQUE, and SQLite counts every "" as equal, so
	// storing the empty string would let exactly one email-less account exist.
	var emailArg any
	if email != "" {
		emailArg = email
	}

	apID := ap.UserAPID(ap.GetDomain(), userID)
	_, err = tx.Exec(
		`INSERT INTO users (id, email, username, display_name, role, created_at, updated_at, ap_id, start_on_my_quilt) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		userID, emailArg, username, displayName, role, now, now, apID,
	)
	if err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}
	if role == "admin" {
		log.Printf("auth: first account %q created — bootstrapped as instance admin", username)
	}

	// Increment use count.
	_, err = tx.Exec(`UPDATE invite_links SET use_count = use_count + 1 WHERE id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("increment use count: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}

	// Generate keypair for ActivityPub federation.
	if _, _, err := ap.EnsureUserKeypair(db, userID); err != nil {
		log.Printf("auth: ensure keypair for user %s: %v", userID, err)
	}

	return &model.User{
		ID:          userID,
		Email:       email,
		Username:    username,
		DisplayName: displayName,
		Role:        role,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

// NewPatchInviteToken mints the secret in a patch's invite link or emailed
// invitation (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md). The
// same 256 bits as every other token here; HashToken is its stored form.
func NewPatchInviteToken() (string, error) {
	return generateToken()
}
