// A patch's logo on its tile: a one-colour print laid over the fabric
// (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md). Not part of the
// block, so it is never stretched onto the lattice with it, never repeated
// on a cover, and comes off without touching the patch's appearance.
import { paletteForPatch } from './quiltTheme.js';
import { logoPrintURL, logoPrintBox, LOGO_BADGE_Y } from './logo.js';

export { LOGO_BADGE_Y };

/**
 * Give a tile its print, if its patch has an approved logo. It joins the
 * tile's slots beside the corner marks, so the pass that re-places those on
 * a zoom or a badge change places it too (placeLogoPrint).
 *
 * One plain image: the server answers the print already coloured, so there
 * is no filter or mask for the browser to composite on every frame.
 * A patch drawn from another quilt's snapshot wears none: its logo's
 * address is on that quilt, not this one.
 */
export function drawLogoPrint(entry) {
  const data = entry.tile.data;
  if (!data.logo?.url || data._source) return;
  const slots = paletteForPatch(data.id, data.appearance).slots;
  const g = entry.inner.append('g')
    .attr('class', 'logo-print')
    .style('pointer-events', 'none');
  // Drawn one unit square; placeLogoPrint scales it to its place.
  g.append('image')
    .attr('href', logoPrintURL(data.logo, slots))
    .attr('width', 1).attr('height', 1)
    .attr('preserveAspectRatio', 'xMidYMid meet');
  entry.slots.set('logo', { g, corner: null });
}

/**
 * Put a tile's print where it belongs at zoom `k`: the middle third, moved
 * up when the tile wears a name badge, and not drawn on a tile too small
 * for it to read.
 */
export function placeLogoPrint(g, tile, k, badged) {
  const box = logoPrintBox(tile.pxSize, k, badged);
  if (!box) {
    g.style('display', 'none');
    return;
  }
  g.style('display', null)
    .attr('transform', `translate(${box.x},${box.y}) scale(${box.side})`);
}
