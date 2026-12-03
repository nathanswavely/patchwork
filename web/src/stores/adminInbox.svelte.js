/**
 * Tells the admin shell that a review queue changed, so the Review badge
 * and the sidebar counts re-read GET /api/v1/admin/overview without a
 * navigation. A decision on a queue page leaves the URL where it was, and
 * the shell otherwise re-reads only when the path moves.
 *
 * The shell still does the one read; this is only the nudge.
 */

let version = $state(0);

export function adminInboxVersion() {
  return version;
}

/** Call after any act that moves an item out of (or into) a review queue. */
export function adminInboxChanged() {
  version += 1;
}
