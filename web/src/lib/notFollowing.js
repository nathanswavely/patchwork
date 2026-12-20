// "Not following yet": the lens that hides the patches a signed-in reader
// already holds, so the list shows what they are missing (issue #579).
//
// It reads standing the server already states for the whole quilt, never a
// page of it. `GET /api/v1/nodes/tree` is not paged and every row carries
// `viewer_standing`; the membership store walks every page of `me/nodes`.
// So the lens is right for a reader in two hundred patches, which is the
// case a filter over the first twenty rows gets wrong.

// Following counts, and so does being a member or an admin: all three are
// patches the reader already has. A pending request is not one of them.
// The patch is still something they are waiting on, not something they hold.
const HELD = new Set(['admin', 'member', 'follower']);

// Whether the reader already holds this patch. `role` is a second opinion
// from the membership store, for a surface that keeps one; a remote follow
// (a row from another quilt, `_source`) is a follow by definition.
export function alreadyHeld(patch, role) {
  return !!patch?._source || HELD.has(patch?.viewer_standing) || HELD.has(role);
}

// The patches the reader does not hold yet. `kept` is the ids followed
// from this list while the lens was on: they stay where they are, heart
// filled, until the lens is next switched, because a card that vanishes
// under the finger that just pressed it reads as an error.
export function notFollowingYet(patches, { roleOf = null, kept = null } = {}) {
  return patches.filter((p) => kept?.has(p.id) || !alreadyHeld(p, roleOf?.(p)));
}
