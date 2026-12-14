package handler

import (
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// recentOrSteppedUp reports whether the requesting session either holds a live
// step-up window or was created within auth.FreshSessionWindow.
//
// Factor-management endpoints (passkey enrollment, passkey revocation, and
// recovery-code regeneration) gate on this rather than unconditional
// SudoRequired: a person who just signed in via magic link after losing their
// passkey — or a suspended user signing in to enroll a passkey and delete
// their account — has a fresh session and proceeds without friction, while a
// stolen long-lived session cookie cannot enroll an attacker passkey or mint
// fresh recovery codes to bypass SudoRequired.
func recentOrSteppedUp(db *database.DB, r *http.Request) bool {
	if middleware.SudoSatisfied(db, r) {
		return true
	}
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil {
		return false
	}
	return auth.SessionIsFresh(db, cookie.Value, auth.FreshSessionWindow)
}
