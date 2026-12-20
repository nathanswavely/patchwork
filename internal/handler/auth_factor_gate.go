package handler

import (
	"net/http"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// requireFactorPresence gates the four routes that change how a person proves
// who they are: adding a passkey (begin and finish), removing one, and making
// a new set of recovery codes
// (docs/adr/2026-12-14-a-fresh-sign-in-can-change-your-passkeys.md).
//
// It passes when any of these holds, and otherwise writes the refusal and
// returns false:
//
//   - the account has no factor yet (no passkey and no unused recovery code),
//     so there is nothing a stolen session could take over that it does not
//     already hold, and on a quilt with no mail relay the session may be the
//     person's only door;
//   - the session holds a live step-up window (a passkey or a recovery code
//     older than this sign-in, docs/adr/099);
//   - the session was created within auth.FreshSessionWindow, so a person who
//     lost their passkey recovers by signing in again.
//
// A fresh sign-in never opens the step-up window itself: wipe, export and the
// other SudoRequired routes still ask for a passkey or a recovery code.
func requireFactorPresence(db *database.DB, w http.ResponseWriter, r *http.Request, user *model.User) bool {
	hasPasskey := auth.HasCredential(db, user.ID)
	if !hasPasskey {
		// An error counting codes falls through to the gate rather than
		// treating the account as factorless.
		if _, remaining, err := auth.CountRecoveryCodes(db, user.ID); err == nil && remaining == 0 {
			return true
		}
	}
	if recentOrSteppedUp(db, r) {
		return true
	}

	code := "sudo_required"
	message := "Confirm with your passkey, or sign out and back in: for a few minutes after signing in you can change your passkeys and recovery codes."
	if !hasPasskey {
		code = "passkey_required"
		message = "Confirm with a recovery code, or sign out and back in: for a few minutes after signing in you can change your passkeys and recovery codes."
	}
	writeJSONStatus(w, http.StatusForbidden, map[string]interface{}{
		"error":                message,
		"code":                 code,
		"fresh_signin_minutes": int(auth.FreshSessionWindow.Minutes()),
	})
	return false
}

// recentOrSteppedUp reports whether the requesting session either holds a live
// step-up window or was created within auth.FreshSessionWindow.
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
