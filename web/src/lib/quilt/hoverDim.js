// Hover dim (docs/adr/112) for QuiltCanvas.
//
// Pointing at a tile scrims every *other* tile, rather than darkening the
// one under the pointer as this used to. Dim and mute are deliberately
// different channels: if hover muted, a reader already in muted colors
// would get nothing at all from hovering, which is the reader most likely
// to want it.
//
// Recolouring is not available here — the fabric is built once and batched
// by paint within spatial chunks (docs/adr/066), so a recolour invalidates
// every batch on every pointer move. Every tile already carries a
// transparent .overlay rect, so this is one attribute per tile.
//
// It engages on a dwell and releases on a delay, and crossing from tile to
// tile just moves the lit hole. Without that, panning across a dense quilt
// strobes the whole canvas — the same failure the name badges spent
// LABEL_KEEP and a ramp-not-a-cutoff avoiding for a single pill.

export const DIM_DWELL_MS = 150;
export const DIM_RELEASE_MS = 120;

export function createHoverDim({ getSvgSelection, getCornerMarks }) {
  let dimEngageTimer = null;
  let dimReleaseTimer = null;
  let dimLitPatchId = null;

  function paintDim(litPatchId) {
    const svgSelection = getSvgSelection();
    if (!svgSelection) return;
    svgSelection.selectAll('.overlay').attr('fill', 'var(--color-quilt-dim)');
    const entry = litPatchId ? getCornerMarks().get(litPatchId) : null;
    if (entry) entry.inner.select('.overlay').attr('fill', 'transparent');
    dimLitPatchId = litPatchId;
  }

  /** Drop the dim without touching the DOM — for a rebuild, which is about
   *  to replace every overlay with a fresh transparent one anyway. */
  function resetDim() {
    clearTimeout(dimEngageTimer);
    clearTimeout(dimReleaseTimer);
    dimEngageTimer = null;
    dimReleaseTimer = null;
    dimLitPatchId = null;
  }

  function clearDim() {
    dimReleaseTimer = null;
    const svgSelection = getSvgSelection();
    // A finger's pointerleave lands here after every touch: rewriting 124 fills that are already clear restarted their transition and repainted the quilt.
    if (svgSelection && dimLitPatchId !== null) svgSelection.selectAll('.overlay').attr('fill', 'transparent');
    dimLitPatchId = null;
  }

  function engageDim(patchId) {
    clearTimeout(dimReleaseTimer);
    dimReleaseTimer = null;
    // Already dimmed: move the hole immediately, so crossing tiles reads as
    // one continuous state rather than a flicker per boundary.
    if (dimLitPatchId !== null) {
      paintDim(patchId);
      return;
    }
    clearTimeout(dimEngageTimer);
    dimEngageTimer = setTimeout(() => {
      dimEngageTimer = null;
      paintDim(patchId);
    }, DIM_DWELL_MS);
  }

  function releaseDim() {
    clearTimeout(dimEngageTimer);
    dimEngageTimer = null;
    clearTimeout(dimReleaseTimer);
    dimReleaseTimer = setTimeout(clearDim, DIM_RELEASE_MS);
  }

  return {
    paintDim,
    resetDim,
    clearDim,
    engageDim,
    releaseDim,
    get litPatchId() { return dimLitPatchId; },
  };
}
