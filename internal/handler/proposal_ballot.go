package handler

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// castResult is what castVoteTx did: the ballot's id and the reason comment
// it created, or the refusal to send.
type castResult struct {
	voteID, reasonID string
	status           int
	errMsg           string
	retry            bool
}

// castVoteTx writes a ballot and, where the terms ask for one, its reason, in
// one transaction. It reads the caller's existing ballot inside that
// transaction, so what it decides from is what it writes over.
func castVoteTx(db *database.DB, proposalID, userID, value string, needsReason bool, newReasonID, reasonBody string) castResult {
	fail := func(status int, msg string) castResult { return castResult{status: status, errMsg: msg} }
	const needReasonMsg = "a reject on this proposal needs a reason"

	tx, err := db.Begin()
	if err != nil {
		return fail(http.StatusInternalServerError, "failed to cast vote")
	}
	defer func() { _ = tx.Rollback() }()

	// The caller's ballot so far, and the comment it is linked to if that
	// comment still exists.
	var existingID, existingValue string
	var linkedComment sql.NullString
	err = tx.QueryRow(
		`SELECT v.id, v.value, c.id FROM votes v LEFT JOIN proposal_comments c ON c.id = v.comment_id
		 WHERE v.proposal_id = ? AND v.user_id = ?`, proposalID, userID,
	).Scan(&existingID, &existingValue, &linkedComment)
	hadVote := err == nil
	if err != nil && err != sql.ErrNoRows {
		return fail(http.StatusInternalServerError, "failed to cast vote")
	}

	var linkID any // nil clears the link
	keptLink := false
	reasonID := ""
	if needsReason {
		if hadVote && existingValue == "reject" && linkedComment.Valid {
			// Re-cast as it stands.
			linkID, keptLink = linkedComment.String, true
		} else {
			if reasonBody == "" {
				return fail(http.StatusBadRequest, needReasonMsg)
			}
			reasonID = newReasonID
			if err := insertProposalComment(tx, reasonID, proposalID, nil, userID, reasonBody); err != nil {
				return fail(http.StatusInternalServerError, "failed to cast vote")
			}
			linkID = reasonID
		}
	}

	if hadVote {
		_, err = tx.Exec("UPDATE votes SET value = ?, comment_id = ?, created_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?", value, linkID, existingID)
	} else {
		existingID = auth.NewUUIDv7()
		_, err = tx.Exec(
			`INSERT INTO votes (id, proposal_id, user_id, value, comment_id) VALUES (?, ?, ?, ?, ?)`,
			existingID, proposalID, userID, value, linkID,
		)
	}
	if err != nil {
		msg := err.Error()
		switch {
		case !hadVote && strings.Contains(msg, "UNIQUE"):
			return castResult{retry: true}
		case keptLink && strings.Contains(msg, "FOREIGN KEY"):
			// The comment went between the read and the write: the reject is
			// no longer explained, so it is owed a reason like a new one.
			return fail(http.StatusBadRequest, needReasonMsg)
		}
		return fail(http.StatusInternalServerError, "failed to cast vote")
	}
	if err := tx.Commit(); err != nil {
		return fail(http.StatusInternalServerError, "failed to cast vote")
	}
	return castResult{voteID: existingID, reasonID: reasonID}
}
