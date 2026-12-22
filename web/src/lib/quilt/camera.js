// Pure camera, viewport fit, in-view filtering, and layout math for QuiltCanvas.
import { fitInsets, clampFitScale } from '../quiltSupport.js';
import { textMatches } from '../textMatch.js';

/** Filter tree children by active tags and search query, returning matching IDs. */
export function filterVisibleIds(children, filterTags, searchQuery) {
  if (!children) return new Set();
  let list = children;
  if (filterTags.length > 0) {
    list = list.filter((n) => (n.tags || []).some((t) => filterTags.includes(t)));
  }
  if (searchQuery.trim()) {
    list = list.filter((n) =>
      textMatches(n.name, searchQuery) || textMatches(n.description, searchQuery));
  }
  return new Set(list.map((c) => c.id));
}

/**
 * Bounding box of visible tiles (including the open square, excluding other fillers).
 * Accepts either pixel tiles directly or tileMap entries ({ tile, visible }).
 */
export function computeVisibleTilesBounds(items, { checkVisible = false } = {}) {
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;
  for (const item of items) {
    const tile = checkVisible ? item.tile : item;
    if (checkVisible && !item.visible) continue;
    // The open square is in the fit: it is the one filler meant to be seen.
    if (tile.isFiller && !tile.isOpen) continue;
    minX = Math.min(minX, tile.px);
    minY = Math.min(minY, tile.py);
    maxX = Math.max(maxX, tile.px + tile.pxSize);
    maxY = Math.max(maxY, tile.py + tile.pxSize);
  }
  if (minX === Infinity) return null;
  return { minX, minY, maxX, maxY };
}

/**
 * Compute fit padding and clamped scale for a tile bounding box within the
 * visible (non-overlaid) area of the container.
 */
export function computeFitView({ bounds, vw, vh, insetRight, insetTop, baseUnit }) {
  if (!bounds) return null;
  const { minX, minY, maxX, maxY } = bounds;
  const { fitPadLeft, padding, narrow } = fitInsets(vw);
  const fitPadRight = Math.round(vw * insetRight);
  const availW = vw - fitPadLeft - fitPadRight - padding * 2;
  const availH = vh - insetTop - padding * 2;
  const targetK = Math.min(availW / (maxX - minX), availH / (maxY - minY), 2.0);
  return {
    minX,
    minY,
    maxX,
    maxY,
    fitPadLeft,
    fitPadRight,
    k: clampFitScale(targetK, narrow, baseUnit),
  };
}

/** Compute the { tx, ty, k } translation and scale that centers `fit` in the visible viewport. */
export function computeFitTransform({ fit, offsetX, offsetY, vw, vh, insetTop }) {
  const { minX, minY, maxX, maxY, fitPadLeft, fitPadRight, k } = fit;
  const bcx = offsetX + (minX + maxX) / 2;
  const bcy = offsetY + (minY + maxY) / 2;
  return {
    tx: (vw + fitPadLeft - fitPadRight) / 2 - bcx * k,
    ty: (vh + insetTop) / 2 - bcy * k,
    k,
  };
}

/** Centering offset and total pixel dimensions for a layout in the visible area. */
export function computeCenterOffset(layout, baseUnit, vw, vh, insetRight) {
  const padLeft = 0;
  const padRight = Math.round(vw * insetRight);
  const totalW = (layout.maxCol - layout.minCol) * baseUnit;
  const totalH = (layout.maxRow - layout.minRow) * baseUnit;
  return {
    padRight,
    totalW,
    totalH,
    oX: padLeft + ((vw - padLeft - padRight) - totalW) / 2,
    oY: (vh - totalH) / 2,
  };
}

/**
 * Which patches are currently inside the visible viewport (docs/adr/074).
 * A tile counts as in view when its rectangle intersects the visible region
 * left of the overlaid cards pane (`insetRight`).
 */
export function computeInViewIds({ placedTiles, transform, offsetX, offsetY, vw, vh, insetRight }) {
  if (!vw || !vh || !placedTiles.length) return null;
  const rightEdge = vw - vw * insetRight;
  const ids = [];
  for (const tile of placedTiles) {
    const id = tile.data?.id;
    if (!id) continue;
    const s = tile.pxSize * transform.k;
    const x = transform.x + (offsetX + tile.px) * transform.k;
    const y = transform.y + (offsetY + tile.py) * transform.k;
    if (x + s < 0 || x > rightEdge || y + s < 0 || y > vh) continue;
    ids.push(id);
  }
  return ids;
}

/** Horizontal shift to keep the quilt centred when the cards pane changes width (docs/adr/111). */
export function computePaneShiftDx(vw, prevInsetRight, nextInsetRight) {
  if (!vw) return 0;
  return (Math.round(vw * prevInsetRight) - Math.round(vw * nextInsetRight)) / 2;
}
