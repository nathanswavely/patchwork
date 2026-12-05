/**
 * The open square (docs/adr/2026-12-04-a-signed-in-person-starts-on-their-own-quilt.md).
 *
 * A signed-in person now starts on My Quilt, and a new one's is empty or
 * nearly so. The scope switcher is a menu in the bar, which nothing on a
 * thin quilt tells you to open, so the way out to the rest of the quilt is
 * put where the person is already looking: one more square beside their
 * patches, unsewn, that opens discovery mode (docs/adr/075).
 *
 * It is a statement about the quilt, not a prompt to dismiss: it shows while
 * My Quilt holds fewer than OPEN_SQUARE_BELOW patches and stops on its own
 * once it holds that many. Nothing is stored.
 */

/** My Quilt shows the open square while it holds fewer patches than this. */
export const OPEN_SQUARE_BELOW = 5;

/** Where the open square leads: discovery asks a question and ends in follows. */
export const OPEN_SQUARE_HREF = '/discover';

/**
 * Whether a quilt of `count` patches, in `scope`, shows the open square.
 * Zero is excluded: an empty My Quilt has its own empty state, which offers
 * the whole quilt as well as discovery.
 */
export function showsOpenSquare(scope, count) {
  return scope === 'my' && count > 0 && count < OPEN_SQUARE_BELOW;
}
