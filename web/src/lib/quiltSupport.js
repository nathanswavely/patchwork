// Pure helpers moved out of QuiltCanvas.svelte: fit padding, tile lists, HTML
// escaping and pointer maths. None reads component state.
import { NARROW_VW, LABEL_MIN_PX, ZOOM_MIN, ZOOM_MAX } from './quiltTuning.js';

/** Fit padding — a phone can't spare the desktop gutters. */
export function fitInsets(vw) {
  const narrow = vw <= NARROW_VW;
  return { fitPadLeft: narrow ? 8 : 72, padding: narrow ? 16 : 60, narrow };
}

/**
 * Pixel size of one grid cell. The only thing about the container the tile
 * geometry depends on: the packing itself (quiltLayout / composeGroupLayouts)
 * takes no size input, so two container sizes that agree here produce
 * identical tiles — which is what lets handleResize skip the rebuild.
 */
export function computeBaseUnit(vw, vh, n, insetRight) {
  const contentSize = Math.min(vw - Math.round(vw * insetRight) - 32, vh - 64);
  const gridSide = Math.ceil(Math.sqrt(n * 3) * 1.3);
  return Math.max(30, Math.min(80, Math.floor(contentSize / gridSide)));
}

/**
 * Clamp a fit scale to the zoom extent, and on narrow viewports floor it so
 * the smallest tile still clears the label threshold. Fitting the whole
 * quilt into a phone screen leaves every tile too small to be labeled — the
 * quilt reads as anonymous confetti. Better to start legible and let the
 * person pan.
 */
export function clampFitScale(targetK, narrow, baseUnit) {
  const k = Math.max(ZOOM_MIN, Math.min(ZOOM_MAX, targetK));
  if (!narrow) return k;
  return Math.max(k, Math.min(2.4, (LABEL_MIN_PX + 8) / baseUnit));
}

export function escapeHtml(str) {
  if (!str) return '';
  return str.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

export function touchById(list, id) {
  for (const t of list) if (t.identifier === id) return t;
  return null;
}

export function touchDistance(a, b) {
  return Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
}

// A pointer that hovers. Touch never does — a finger's pointerenter is
// the front half of a tap — so a tip shown for it would outlive the only
// gesture that could dismiss it. Pen and mouse both hover.
export function isHoverPointer(event) {
  return event.pointerType !== 'touch';
}

/** The sewn tiles of a layout, in lattice coordinates. */
export function qxTiles(layout) {
  return layout.tiles.filter(t => !t.isOpen && t.gridPos).map(t => ({
    col: t.gridPos.col - layout.minCol,
    row: t.gridPos.row - layout.minRow,
    size: t.currentSize,
    id: t.isFiller ? null : t.data?.id,
    tags: t.isFiller ? [] : (t.data?.tags || []),
  }));
}
