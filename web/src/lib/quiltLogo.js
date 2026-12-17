// A patch's logo on its tile
// (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md): the picture, in the
// square of the block its draft names. The square is carried through the
// same warp as the block's pieces, so it sits where the fabric under it
// does; the picture itself is one plain upright image.
import { logoSquareBox } from './draftGeometry.js';

/**
 * Draw a tile's logo into its fabric group. `warp` is the tile's own, the
 * one its pieces were stretched through, so it already carries the block's
 * rotation. A patch drawn from another quilt's snapshot wears none: its
 * logo's address is on that quilt, not this one.
 */
export function drawTileLogo(fabricG, data, warp) {
  if (!data?.logo?.url || data._source) return;
  const box = logoSquareBox(data.appearance?.block);
  if (!box) return;
  const cu = box.x + box.side / 2;
  const cv = box.y + box.side / 2;
  const [cx, cy] = warp(cu, cv);
  const [lx, ly] = warp(box.x, cv);
  const [rx, ry] = warp(box.x + box.side, cv);
  const side = Math.hypot(rx - lx, ry - ly);
  fabricG.append('image')
    .attr('class', 'block-logo')
    .attr('href', data.logo.url)
    .attr('x', cx - side / 2).attr('y', cy - side / 2)
    .attr('width', side).attr('height', side)
    .attr('preserveAspectRatio', 'xMidYMid meet')
    .style('pointer-events', 'none');
}
