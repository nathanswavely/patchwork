// The corner marks' constants and the marks' pure rules, moved out of
// QuiltCanvas.svelte.
import { luminance, contrastRatio, paletteForPatch } from './quiltTheme.js';
import { blockPieces, getRotation } from './quiltBlocks.js';
import { insidePolygon } from './quiltGap.js';

// Corner marks: an on-screen size, like a name badge, not a share of the
// tile — see updateCornerMarks. MARK_PX is the square a mark occupies,
// MARK_INSET its gap from the tile's corner, both in canonical units
// that the counter-scale turns into screen pixels.
export const MARK_PX = 22;
export const MARK_INSET = 6;
// A mark never eats more than this share of the tile it sits on, and below
// MARK_MIN_PX on screen it's an illegible speck, so it goes. The share cap
// is load-bearing because two marks can share the top edge: at
// LABEL_MIN_PX a pair of full-size marks plus their insets would not fit.
export const MARK_TILE_SHARE = 0.3;
export const MARK_MIN_PX = 9;
// A mark is a bare glyph on the fabric, with no disc under it (CONTEXT.md
// "Corner mark"). The discs were the noise: a colored circle with a ring
// and a shadow in up to three corners of every tile, on a surface whose
// whole job is to show fabric. The glyph is larger than it was inside a
// disc, since it no longer has one to read against.
export const MARK_GLYPH_PX = MARK_PX * 0.72;
// What lets a bare glyph read on any fabric: a soft dark spot behind it
// that fades to nothing, so a white glyph holds on pale cloth without the
// mark drawing a shape of its own. A dark edge stroked around the glyph
// was tried first and made every tile look busy: it traced each glyph's
// outline in black. Hardcoded black in both themes, for the reason the
// tile's own pillow shadow is: --lt-shadow-color inverts with the theme
// because it is built for chrome on the page canvas, and on arbitrary
// fabric a pale halo either disappears or reads as a glow. One gradient,
// shared by every mark (buildLayout defines it); the radius is a little
// past the glyph's corners so the fade finishes on bare fabric.
export const MARK_SHADOW_ID = 'pw-mark-shadow';
export const MARK_SHADOW_R = MARK_PX * 0.6;
export const MARK_SHADOW_STOPS = [[0, 0.42], [0.55, 0.28], [1, 0]];
// ...and only where the glyph needs it (markNeedsShadow). A glyph that
// already clears WCAG's 3:1 floor for graphics against every fabric it
// can land on goes bare, which on a quilt of saturated and dark fabric is
// most of them. MARK_SHADOW_UNDER is the wash the glyph's own edge gets:
// the glyph reaches about 60% of the way out, where the fade has come
// down to its middle stop, so that stop is the honest one to judge by.
export const MARK_MIN_CONTRAST = 3;
export const MARK_SHADOW_UNDER = MARK_SHADOW_STOPS[1][1];
// How far into the tile, from its corner and as a share of its side, a
// glyph can ever reach: at the largest a mark is drawn relative to its
// tile (MARK_TILE_SHARE), the far edge of the glyph. Closer in the mark
// holds its screen size while the tile grows, so it covers less of the
// tile, always inside this square. Sampled MARK_SAMPLES to a side.
export const MARK_REACH = (MARK_INSET + (MARK_PX + MARK_GLYPH_PX) / 2) / MARK_PX * MARK_TILE_SHARE;
export const MARK_SAMPLES = 5;
// The motif is white whatever the patch's colors: it says what a patch is,
// and the fabric already says how it looks. Status glyphs keep their own
// colors (gold star, red heart), which is how they stay distinct from it.
export const MARK_MOTIF_FILL = '#fff';
// Where each slot's group anchors on the tile (a fraction of the tile's
// side) and which way it draws inward from there.
export const MARK_CORNERS = {
  tl: { ax: 0, ay: 0, sx: 1, sy: 1 },
  br: { ax: 1, ay: 1, sx: -1, sy: -1 },
};

/**
 * Whether a glyph of this color needs the shadow to read on these
 * fabrics. Only if some fabric falls under the contrast floor, and only if
 * the shadow actually helps: a dark wash raises contrast for a pale glyph
 * and lowers it for a dark one, so the red heart on white fabric is
 * already at its best bare. Judged against the worst fabric, since the
 * glyph may land on any of them. A color that cannot be read gets the
 * shadow, which is the state every mark was in before this check.
 */
export function markNeedsShadow(glyphFill, fabrics) {
  const glyphL = luminance(glyphFill);
  if (glyphL === null || fabrics.length === 0) return true;
  let bare = Infinity, shaded = Infinity;
  for (const fill of fabrics) {
    const plain = luminance(fill);
    if (plain === null) return true;
    bare = Math.min(bare, contrastRatio(glyphL, plain));
    shaded = Math.min(shaded, contrastRatio(glyphL, luminance(fill, MARK_SHADOW_UNDER)));
  }
  return bare < MARK_MIN_CONTRAST && shaded > bare;
}

/**
 * The fabrics a glyph in this corner can land on, at any zoom: the block's
 * pieces sampled across the corner's MARK_REACH square, topmost piece
 * first since later pieces paint over earlier ones. Read from the block's
 * own geometry rather than the screen, so it costs one pass per tile at
 * build and nothing while the quilt moves.
 *
 * The lattice's wobble is ignored: it moves a seam by a few percent of the
 * tile, and the sample square is already the widest the glyph can reach.
 * Rotation is not, since it decides which corner of the block is here.
 */
export function fabricsUnderCorner(entry, corner) {
  entry.fabrics ??= {};
  if (entry.fabrics[corner]) return entry.fabrics[corner];
  const { data } = entry.tile;
  entry.pieces ??= blockPieces(data.id, paletteForPatch(data.id, data.appearance), data.appearance);
  // The warp turns block space into the tile about its center; undo it.
  const rad = (-getRotation(data.id, data.appearance) * Math.PI) / 180;
  const cos = Math.cos(rad), sin = Math.sin(rad);
  const { ax, ay, sx, sy } = MARK_CORNERS[corner];
  const fills = new Set();
  for (let i = 0; i < MARK_SAMPLES; i++) {
    for (let j = 0; j < MARK_SAMPLES; j++) {
      const dx = ax + sx * MARK_REACH * (i + 0.5) / MARK_SAMPLES - 0.5;
      const dy = ay + sy * MARK_REACH * (j + 0.5) / MARK_SAMPLES - 0.5;
      const u = dx * cos - dy * sin + 0.5;
      const v = dx * sin + dy * cos + 0.5;
      for (let p = entry.pieces.length - 1; p >= 0; p--) {
        if (insidePolygon(u, v, entry.pieces[p].pts)) {
          fills.add(entry.pieces[p].fill);
          break;
        }
      }
    }
  }
  return (entry.fabrics[corner] = [...fills]);
}

/**
 * What the role mark means, in words (F-030). The star is shared by admin
 * and member, so its name says which; the heart says follow. Used for the
 * mark's own accessible name and the tile's hover tip, so the two agree.
 */
export function roleMarkName(role) {
  if (role === 'admin') return "You're an admin here";
  if (role === 'member') return "You're a member here";
  if (role === 'follower') return 'You follow this patch';
  return '';
}

/**
 * Draw one corner mark into a tile's group and record it in the tile's
 * slots. Moved here from QuiltCanvas.svelte with the rest of the marks'
 * rules; it reads nothing but the entry it is handed.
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
