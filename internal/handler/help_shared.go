package handler

import (
	"fmt"
	"time"
)

// Rules about help requests that more than one part of the feature runs.

// helpErase empties a help request's personal columns and stamps erased_at:
// what the recipient said they needed, where, and what they were told when it
// was declined. The row stays, so the patch can still count what it did. Its
// recipient is erased too once no other request of theirs is left unerased,
// since a name and a way to reach somebody is kept only while something is
// being done for them (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md;
// docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md, decision
// 6, for when the clock starts on a match). The sweep and account deletion
// both erase through here, so there is one rule for what erasing means.
func helpErase(tx sqlExecutor, requestID string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	var recipientID string
	if err := tx.QueryRow(`SELECT recipient_id FROM help_requests WHERE id = ?`, requestID).Scan(&recipientID); err != nil {
		return fmt.Errorf("help request %s: %w", requestID, err)
	}
	if _, err := tx.Exec(
		`UPDATE help_requests
		    SET description = '', address = '', declined_message = '',
		        erased_at = COALESCE(erased_at, ?), updated_at = ?
		  WHERE id = ?`, now, now, requestID); err != nil {
		return fmt.Errorf("erase help request: %w", err)
	}
	var others int
	if err := tx.QueryRow(
		`SELECT COUNT(*) FROM help_requests WHERE recipient_id = ? AND erased_at IS NULL`,
		recipientID).Scan(&others); err != nil {
		return fmt.Errorf("count recipient's requests: %w", err)
	}
	if others > 0 {
		return nil
	}
	return helpEraseRecipient(tx, recipientID, now)
}

// helpEraseRecipient empties a recipient's name, the way to reach them and
// the account they asked from. Kept apart from helpErase only because account
// deletion erases a recipient who may have no request at all.
func helpEraseRecipient(tx sqlExecutor, recipientID, now string) error {
	if _, err := tx.Exec(
		`UPDATE help_recipients
		    SET name = '', contact = '', user_id = NULL,
		        erased_at = COALESCE(erased_at, ?), updated_at = ?
		  WHERE id = ?`, now, now, recipientID); err != nil {
		return fmt.Errorf("erase help recipient: %w", err)
	}
	return nil
}
