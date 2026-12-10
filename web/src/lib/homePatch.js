/**
 * The home patch offer
 * (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).
 *
 * The quilt says which patch it offers newcomers (`home_patch` on
 * GET /api/v1/instance), and says it only while the offer would be true for
 * anybody: active, public, not moved, taking members. That read cannot know
 * the viewer. This is the other half, decision 4: whether *this person* is
 * offered it, from what a client already reads about them.
 *
 * Pure, so the rule can be tested as a rule. The server stays the authority:
 * the join endpoint refuses a banned person whatever is drawn here.
 */

/**
 * @param {{slug: string, name: string, membership_policy: string} | null} home
 *   `home_patch` from the instance read.
 * @param {{
 *   role?: string,          // the viewer's active role on it, '' for none
 *   requested?: boolean,    // an unanswered join request
 *   invited?: boolean,      // an unanswered invitation
 *   banned?: boolean,       // `is_banned` on GET /nodes/{slug}
 *   liningStatus?: string,  // `lining_status` on GET /nodes/{slug}
 *   hidesAmended?: boolean, // the viewer's own hide_amended_linings
 * }} standing
 * @returns {null | {slug: string, name: string, policy: string, kind: 'join' | 'ask'}}
 *   null for no offer. `join` makes a member at once; `ask` sends a request.
 */
export function homePatchOffer(home, standing = {}) {
  if (!home || !home.slug) return null;
  // An offer nobody can take is not one. The server already withholds an
  // invitation-only patch; an unknown policy is treated the same way.
  const kind =
    home.membership_policy === 'open' ? 'join'
      : home.membership_policy === 'approval_required' ? 'ask'
        : null;
  if (!kind) return null;

  const { role = '', requested = false, invited = false, banned = false, liningStatus = '', hidesAmended = false } = standing;
  // Already in. A follower is not: joining is still theirs to choose.
  if (role === 'admin' || role === 'member') return null;
  // Already asked, or already asked in. The invitation is answered on the
  // patch's own page, which is where its Accept and Decline are.
  if (requested || invited) return null;
  if (banned) return null;
  // The person asked not to be shown patches that amended the lining.
  if (hidesAmended && liningStatus === 'diverged') return null;

  return { slug: home.slug, name: home.name || home.slug, policy: home.membership_policy, kind };
}

/**
 * A slug from what an admin typed or pasted: a bare slug, or a link to the
 * patch's page. Anything else comes back trimmed, for the server to refuse.
 */
export function slugFromPatchAddress(text) {
  const t = String(text || '').trim();
  const m = t.match(/\/patches\/([^/?#\s]+)/);
  return m ? decodeURIComponent(m[1]) : t;
}

/** Why a named home patch is not being offered, in words for its admin. */
export const HOME_PATCH_REASONS = {
  gone: 'that patch no longer exists',
  archived: 'that patch is archived',
  unclaimed: 'that patch is unclaimed',
  private: 'that patch is private',
  moved: 'that patch has moved',
  invite_only: 'that patch is invitation only',
  amended_lining_hidden: 'that patch amended the lining, and this quilt hides those',
};
