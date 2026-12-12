package handler

import (
	"database/sql"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// The home patch (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md):
// one ordinary patch an instance admin names, which first-run surfaces offer
// a newcomer to join. Nothing but the two settings reads consults it. The
// patch has no type, no badge and no power, and a handler that branches on
// it is the hierarchy this project does not have.
//
// A new account also starts by following it (decision 5), so a person's
// quilt holds one patch from the first minute. A follow and never a
// membership: a follow has no vote, shows on no profile and does not count
// toward the tile's size, so the patch's members stay the people who chose
// to be, and its quorum stays one they can meet.

// HomePatchPublic is what GET /api/v1/instance says about the home patch,
// and only while it is offered.
type HomePatchPublic struct {
	Slug             string `json:"slug"`
	Name             string `json:"name"`
	MembershipPolicy string `json:"membership_policy"`
}

// HomePatchAdmin is what the admin settings read says: the same patch,
// plus whether newcomers are being offered it and, if not, why.
type HomePatchAdmin struct {
	HomePatchPublic
	Offered bool   `json:"offered"`
	Reason  string `json:"reason"`
}

// Why a named home patch is not offered. Empty means it is.
const (
	homePatchGone          = "gone"
	homePatchArchived      = "archived"
	homePatchUnclaimed     = "unclaimed"
	homePatchPrivate       = "private"
	homePatchMoved         = "moved"
	homePatchInviteOnly    = "invite_only"
	homePatchAmendedHidden = "amended_lining_hidden"
)

// homePatchReasonText says each reason to the admin who is choosing.
var homePatchReasonText = map[string]string{
	homePatchGone:          "that patch no longer exists",
	homePatchArchived:      "that patch is archived",
	homePatchUnclaimed:     "that patch is unclaimed, so nobody is there to join",
	homePatchPrivate:       "that patch is private, so a newcomer could not find it",
	homePatchMoved:         "that patch has moved and no longer takes new members",
	homePatchInviteOnly:    "that patch is invitation only, so a newcomer could not join it",
	homePatchAmendedHidden: "that patch amended the lining, and this quilt hides those",
}

// homePatchReason is the one place the offer rule is written: why the
// patch with this id would not be offered to a newcomer, or "" if it would.
// It answers for nobody in particular. A viewer's own standing (already a
// member, banned, hiding amended linings) is the client's to read.
func homePatchReason(db *database.DB, nodeID string) (HomePatchPublic, string) {
	var p HomePatchPublic
	var status, visibility string
	var movedTo, removedAt sql.NullString
	err := db.QueryRow(
		`SELECT slug, name, membership_policy, status, visibility, moved_to, removed_at
		 FROM nodes WHERE id = ?`, nodeID,
	).Scan(&p.Slug, &p.Name, &p.MembershipPolicy, &status, &visibility, &movedTo, &removedAt)
	if err != nil {
		return p, homePatchGone
	}
	switch {
	case removedAt.Valid && removedAt.String != "":
		return p, homePatchGone
	case status == "archived":
		return p, homePatchArchived
	case status == "unclaimed":
		return p, homePatchUnclaimed
	case status != "active":
		return p, homePatchGone
	case visibility != "public":
		return p, homePatchPrivate
	case strings.TrimSpace(movedTo.String) != "":
		return p, homePatchMoved
	case p.MembershipPolicy == "invite_only":
		return p, homePatchInviteOnly
	}
	if quiltHidesAmendedLinings(db) {
		var body string
		if db.QueryRow("SELECT body FROM governance_docs WHERE node_id = ? AND kind = 'lining'", nodeID).Scan(&body) == nil &&
			governance.LiningStatus(body) == governance.LiningDiverged {
			return p, homePatchAmendedHidden
		}
	}
	return p, ""
}

// publicHomePatch is the home patch as every reader is told it: nil unless
// one is set and would be offered.
func publicHomePatch(db *database.DB) *HomePatchPublic {
	id, ok := settings.Get(db, settings.KeyHomePatch)
	if !ok || id == "" {
		return nil
	}
	p, reason := homePatchReason(db, id)
	if reason != "" {
		return nil
	}
	return &p
}

// adminHomePatch is the home patch as the admin who set it is told it: nil
// only when none is set. A patch that is gone has no slug or name left.
func adminHomePatch(db *database.DB) *HomePatchAdmin {
	id, ok := settings.Get(db, settings.KeyHomePatch)
	if !ok || id == "" {
		return nil
	}
	p, reason := homePatchReason(db, id)
	return &HomePatchAdmin{HomePatchPublic: p, Offered: reason == "", Reason: reason}
}

// followHomePatch gives a newly made account its first follow: the home
// patch, when one is set and offered. Called by the two doors an account is
// made through, after the account exists. It tells nobody, since a follow
// never does, and a failure is not the signup's failure: the person has an
// account either way and can follow the patch themselves.
//
// The audit line is the ordinary follow with where it came from, so the log
// can tell a follow a person made from one the quilt made for them.
func followHomePatch(db *database.DB, userID, ip string) {
	id, ok := settings.Get(db, settings.KeyHomePatch)
	if !ok || id == "" {
		return
	}
	if _, reason := homePatchReason(db, id); reason != "" {
		return
	}
	membershipID := auth.NewUUIDv7()
	res, err := db.Exec(
		`INSERT INTO memberships (id, user_id, node_id, role, status)
		 SELECT ?, ?, ?, 'follower', 'active'
		 WHERE NOT EXISTS (SELECT 1 FROM memberships WHERE user_id = ? AND node_id = ?)`,
		membershipID, userID, id, userID, id,
	)
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n == 1 {
		auth.LogAuditEvent(db, userID, "membership.follow", "membership", membershipID, `{"at":"signup"}`, ip)
	}
}

// homePatchForPlacement is the home patch's id for the one thing the quilt's
// layout does with it: leave its follows out of the shared-follower term
// (tree.go). Every new account follows it, so those follows say nothing
// about which patches share an audience, and counting them would draw the
// home patch toward every patch anybody follows. "" when none is set, which
// excludes nothing. Its members still place like any patch's.
func homePatchForPlacement(db *database.DB) string {
	id, _ := settings.Get(db, settings.KeyHomePatch)
	return id
}
