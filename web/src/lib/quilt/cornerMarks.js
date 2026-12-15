// Corner marks (motif + role glyphs) rendered on QuiltCanvas tiles.
import {
  MARK_PX, MARK_INSET, MARK_TILE_SHARE, MARK_MIN_PX, MARK_GLYPH_PX,
  MARK_SHADOW_ID, MARK_SHADOW_R, MARK_SHADOW_STOPS, MARK_MOTIF_FILL,
  MARK_CORNERS, markNeedsShadow, fabricsUnderCorner, roleMarkName,
} from '../quiltMarks.js';
import {
  createMotifGroup, motifKeyForPatch, createMyPatchStarGroup, createFollowedHeartGroup,
} from '../patchIcons.js';

/**
 * Define the soft shadow every corner mark sits on. In objectBoundingBox
 * units, so one definition fits every circle.
 */
export function appendMarkShadowDefs(contentG) {
  const shadow = contentG.append('defs').attr('class', 'mark-defs')
    .append('radialGradient').attr('id', MARK_SHADOW_ID);
  for (const [offset, alpha] of MARK_SHADOW_STOPS) {
    shadow.append('stop')
      .attr('offset', offset)
      .attr('stop-color', '#000')
      .attr('stop-opacity', alpha);
  }
}

/**
 * Draw one corner mark: a bare glyph in a tile corner, backed by a soft
 * contrast shadow only where the fabric underneath needs one.
 *
 * Deliberately NOT clipped by the tile's raw-edge clipPath: a mark is a
 * status overlay, not fabric (same as label badges), and a userSpaceOnUse
 * clipPath referenced from this translated group would be evaluated in
 * badge-local space, slicing the circle (issue #14).
 *
 * The group is anchored *on* its corner and draws inward, so
 * updateCornerMarks can hold it at a fixed screen size by counter-scaling
 * around that anchor — the corner is the one point that must not drift.
 */
export function drawCornerMark(entry, slot, corner, glyph) {
  const { sx, sy } = MARK_CORNERS[corner];
  const g = entry.inner.append('g')
    .attr('class', `corner-mark corner-mark-${slot}`)
    .style('pointer-events', 'none');
  const cx = sx * (MARK_INSET + MARK_PX / 2);
  const cy = sy * (MARK_INSET + MARK_PX / 2);

  // The shadow is a gradient-filled circle rather than a CSS or SVG blur
  // filter: these transforms are rewritten on every zoom tick, up to three
  // per tile across the whole quilt, and a gradient fill is a plain paint
  // where a filter would be an offscreen pass per mark.
  if (markNeedsShadow(glyph.getAttribute('fill'), fabricsUnderCorner(entry, corner))) {
    g.append('circle')
      .attr('cx', cx).attr('cy', cy).attr('r', MARK_SHADOW_R)
      .attr('fill', `url(#${MARK_SHADOW_ID})`);
  }

  glyph.setAttribute('transform',
    `translate(${cx - MARK_GLYPH_PX / 2},${cy - MARK_GLYPH_PX / 2}) ` +
    glyph.getAttribute('transform'));
  g.node().appendChild(glyph);

  entry.slots.set(slot, { g, corner });
}

export function createCornerMarksController({ getRole, getTransformK, hasLabel }) {
  let cornerMarks = new Map();

  function reset() {
    cornerMarks = new Map();
  }

  function registerTile(tile, inner) {
    const entry = { tile, inner, role: undefined, motif: undefined, slots: new Map() };
    cornerMarks.set(tile.data.id, entry);
    // Identity: the patch's motif, on every tile that has no name badge, so
    // the quilt says what its patches are at zoom levels where no badge
    // survives a collision. A tile that wins one carries the motif inside it
    // instead (syncMotifMarks), so it wears one mark.
    syncMotifMark(entry);
    syncRoleMark(entry);
    return entry;
  }

  /**
   * Bring a tile's motif slot in line with the patch's current motif. The
   * motif resolves through the tag vocabulary (docs/adr/021), which arrives
   * on its own request, so a quilt built before it lands has drawn every tile
   * with the fallback quilt mark; this redraws the ones that have since
   * resolved to something else, without a relayout.
   */
  function syncMotifMark(entry) {
    const key = motifKeyForPatch(entry.tile.data);
    if (entry.motif === key) return;
    entry.motif = key;
    entry.slots.get('motif')?.g.remove();
    drawCornerMark(entry, 'motif', 'tl',
      createMotifGroup(entry.tile.data, MARK_GLYPH_PX, MARK_MOTIF_FILL));
  }

  /**
   * Bring a tile's role slot in line with the viewer's current relationship to
   * that patch: gold star for belonging (admin/member), red heart for a follow,
   * nothing otherwise.
   */
  function syncRoleMark(entry) {
    const role = getRole(entry.tile.data.slug);
    if (entry.role === role && entry.slots.has('role') === !!role) return;
    entry.role = role;
    const existing = entry.slots.get('role');
    if (existing) {
      existing.g.remove();
      entry.slots.delete('role');
    }
    if (role === 'admin' || role === 'member') {
      drawCornerMark(entry, 'role', 'br', createMyPatchStarGroup(MARK_GLYPH_PX));
    } else if (role === 'follower') {
      drawCornerMark(entry, 'role', 'br', createFollowedHeartGroup(MARK_GLYPH_PX));
    }
    // The mark is an image with a name, not decoration: it is the only place
    // on the tile that states the viewer's relationship.
    const drawn = entry.slots.get('role');
    if (drawn) {
      const name = roleMarkName(role);
      drawn.g.attr('role', 'img').attr('aria-label', name);
      drawn.g.append('title').text(name);
    }
  }

  function placeCornerMarks({ tile, slots }, k) {
    // One size for every slot on this tile, so a tile's marks appear and
    // vanish together — sizing them slot by slot leaves zoom levels where a
    // tile wears a heart but no motif. Fixed, except on a tile too small to
    // host a mark: one covering a third of its own patch has stopped being
    // an annotation.
    const px = Math.min(MARK_PX, tile.pxSize * k * MARK_TILE_SHARE);
    const hidden = px < MARK_MIN_PX;
    // The one exception to "together": a tile whose name badge is on screen
    // carries its motif in the badge, and two copies of one mark on one tile
    // is the noise this layout exists to remove.
    const badged = hasLabel(tile.data.id);
    for (const [slot, { g, corner }] of slots) {
      if (hidden || (badged && slot === 'motif')) {
        g.style('display', 'none');
        continue;
      }
      const { ax, ay } = MARK_CORNERS[corner];
      g.style('display', null)
        .attr('transform',
          `translate(${ax * tile.pxSize},${ay * tile.pxSize}) scale(${px / MARK_PX / k})`);
    }
  }

  /**
   * Hold every corner mark at a fixed on-screen size, the way a name badge
   * sits at 13px whatever the zoom.
   */
  function updateCornerMarks() {
    const k = getTransformK();
    for (const entry of cornerMarks.values()) placeCornerMarks(entry, k);
  }

  /**
   * Re-place the corner marks of every tile that gained or lost a name badge
   * since `before`, so the motif moves between the tile's corner and its
   * badge on the same pass that moved the badge.
   */
  function syncMotifMarks(before, labeledPatchIds) {
    const k = getTransformK();
    for (const id of before) {
      if (labeledPatchIds.has(id)) continue;
      const entry = cornerMarks.get(id);
      if (entry) placeCornerMarks(entry, k);
    }
    for (const id of labeledPatchIds) {
      if (before.has(id)) continue;
      const entry = cornerMarks.get(id);
      if (entry) placeCornerMarks(entry, k);
    }
  }

  return {
    get map() { return cornerMarks; },
    get size() { return cornerMarks.size; },
    values: () => cornerMarks.values(),
    get: (id) => cornerMarks.get(id),
    reset,
    registerTile,
    syncMotifMark,
    syncRoleMark,
    placeCornerMarks,
    updateCornerMarks,
    syncMotifMarks,
  };
}
