package auth

import (
	"errors"

	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// ErrInviteRequired is the answer to an address with no account on a quilt
// that takes new accounts by invitation only
// (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md).
//
// It is only ever given to somebody who has just proven they hold the
// address, by opening its link in the browser that asked or typing its code,
// which is exactly who username_required used to tell the same thing. The
// request endpoint never gives it, so it cannot be used to ask whether an
// address has an account.
var ErrInviteRequired = errors.New("new accounts on this quilt are by invitation")

// registrationClosed reports whether an address with no account must be
// turned away. The switch never applies while the quilt has no accounts:
// the first one is gated by the bootstrap token (docs/adr/070), so a quilt
// provisioned closed can still be claimed by its operator.
func registrationClosed(q rowQuerier) bool {
	return settings.InviteOnly(q) && !NoUsersExist(q)
}
