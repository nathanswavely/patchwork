// Pure helpers moved out of QuiltCanvas.svelte: fit padding, tile lists, HTML
// escaping and pointer maths. None reads component state.
import { NARROW_VW } from './quiltTuning.js';

/** Fit padding — a phone can't spare the desktop gutters. */
export function fitInsets(vw) {
  const narrow = vw <= NARROW_VW;
  return { fitPadLeft: narrow ? 8 : 72, padding: narrow ? 16 : 60, narrow };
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
