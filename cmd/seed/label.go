package main

import (
	"fmt"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// The seed's own Label (docs/adr/023). A seeded quilt is fiction on purpose
// (docs/adr/009), and before this the only place that said so was the
// README, which a screenshot, a shared link or a hosted example quilt does
// not carry. The Label is the page where a quilt says what it is made of,
// so the seed says it there.
//
// The text lives in this file alone so .slopchop.json can read it as copy.

// seedLabelProse is the Label's body, rendered as Markdown.
const seedLabelProse = `This quilt is loaded with Patchwork's seed data, a fixture for development, tests and evaluation.

Every person and organization here is invented. Only the geography is real.

The steward listed here is invented too, and none of this costs anything to run.

The seed and the software are at [github.com/nathanswavely/patchwork](https://github.com/nathanswavely/patchwork).`

// seedStewardBlurb is the invented steward's own words. A Label cannot
// publish with no listed steward (docs/adr/023), so the seed lists one
// from its cast rather than leave the page unpublished.
const seedStewardBlurb = "A seed account. Not a real person."

// seedStewardEmail names the persona who stewards the seeded quilt: the
// seed's instance admin, which is the chair a real steward usually sits in.
const seedStewardEmail = "admin@localhost"

// seedLabel writes and publishes the Label. Run after the users exist.
func seedLabel(db *database.DB) error {
	var stewardID string
	if err := db.QueryRow(`SELECT id FROM users WHERE email = ?`, seedStewardEmail).Scan(&stewardID); err != nil {
		return fmt.Errorf("find steward %s: %w", seedStewardEmail, err)
	}
	if _, err := db.Exec(`DELETE FROM label_stewards`); err != nil {
		return fmt.Errorf("clear stewards: %w", err)
	}
	if _, err := db.Exec(`DELETE FROM label_cost_items`); err != nil {
		return fmt.Errorf("clear cost items: %w", err)
	}
	if _, err := db.Exec(`INSERT INTO label_stewards (id, user_id, blurb, listed, position)
		VALUES (?, ?, ?, 1, 0)`, auth.NewUUIDv7(), stewardID, seedStewardBlurb); err != nil {
		return fmt.Errorf("add steward: %w", err)
	}
	if _, err := db.Exec(`INSERT INTO label (id, prose, support_url, feedback_url, published)
		VALUES (1, ?, '', '', 1)
		ON CONFLICT(id) DO UPDATE SET prose = excluded.prose,
			support_url = excluded.support_url,
			feedback_url = excluded.feedback_url,
			seamripped_from_name = '', seamripped_from_url = '',
			published = 1,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`,
		seedLabelProse); err != nil {
		return fmt.Errorf("write label: %w", err)
	}
	return nil
}
