/**
 * The gap between tiles, and the quilt's remaining design experiments.
 *
 * Tiles stand a small gap apart and the page shows through
 * (docs/adr/2026-12-09-tiles-stand-a-small-gap-apart.md, which amends
 * docs/adr/066). The gap is geometry, not paint. ADR 066 stretches a tile's
 * block onto the lattice cells it covers; here the block is stretched onto
 * an INSET of that same field, so each tile's edge is an offset of the
 * shared seam curve. Two neighbours read one curve and step back from it, so
 * they cannot overlap and the gap between them follows the wobble. The
 * lattice itself is untouched.
 *
 * The gap is GAP_PX screen pixels while a lattice cell is at most
 * GAP_GROW_FROM_PX across on screen, and grows as the square root of the
 * cell past that, so it does not vanish against tiles a zoom has made large
 * (docs/adr/2026-12-14-the-gap-grows-as-you-zoom-in.md). A tile's inset is
 * world geometry, so holding the gap means re-cutting the fabric, and that
 * happens only when the scale crosses a power of two: inside a tier the gap
 * drifts between about 0.7x and 1.4x of its width, and a zoom is still a
 * transform. The re-cut is cross-faded (recutWithFade) rather than shown
 * in one frame.
 *
 * `?quiltx=...` on the page address tries the alternatives that were looked
 * at for issue #581 and not adopted. Values combine with commas.
 *
 *   gap0     no gap: the shared seam of ADR 066, with its ink and binding
 *   gap1     a hairline, 1.5 px        gap3   a wide gap, 9 px
 *   gapaff   gap width by affinity: a hairline between strongly connected
 *            neighbours, wide between unconnected ones
 *   world    do not hold the gap: it is world geometry and grows with zoom
 *   flatgap  hold the gap at GAP_PX at every zoom, as it was before it grew
 *   dark     a dark backing cloth shows through the gap
 *   sash     a pale sashing cloth shows through the gap
 *   tagsash  the backing under each tile is its category's colour
 *   names    every tile big enough carries its name as a caption inside its
 *            own bottom edge, in place of the floating badges
 *
 * The quilt draws lean by default. Measured in WebKit, which repaints the
 * whole quilt on every frame of a gesture, the bevel, the raking light, the
 * fold image and the wobble along every edge cost more in frame time and in
 * graphics memory than they gave, so they are off and the weave stands down
 * for a pan as it already did for a zoom. Each comes back with a flag:
 *
 *   shade     the bevel and the raking light, clipped to the fabric
 *   inshade   the same shading drawn along lines stepped in from each
 *             tile's edge, so it needs no clip. The clip was the largest
 *             single cost of a frame, more than the strokes it clipped
 *   folds     the fold and wrinkle shading (one image the size of the quilt)
 *   wobble    tile and piece edges follow the lattice's wobble between their
 *             corners instead of running straight (seven times the geometry)
 *   weavepan  the weave stays up while the quilt is panned
 *   full      all of the above, with the clipped shading: the quilt as it
 *             was drawn before
 *
 * And one takes away what is left:
 *
 *   noweave   no weave texture at any zoom
 *
 * One changes how a pan moves the quilt rather than how it is drawn:
 *
 *   scroll    a one-finger pan is the browser's own scroll (lib/quiltScrollPan.js)
 */
const raw = typeof location !== 'undefined'
  ? new URLSearchParams(location.search).get('quiltx') || ''
  : '';
const flags = new Set(raw.split(',').map(s => s.trim()).filter(Boolean));

/** The gap between two tiles, in screen pixels, before it grows. */
export const GAP_PX = 5;

/** A lattice cell this many screen pixels across or smaller keeps GAP_PX. */
export const GAP_GROW_FROM_PX = 90;

/** How the gap grows past that: the cell's growth to this power. */
export const GAP_GROW_EXP = 0.5;

/** How long a re-cut quilt takes to fade in over the one it replaces. */
export const GAP_FADE_MS = 220;

const WIDTHS = { gap0: 0, gap1: 1.5, gap2: GAP_PX, gap3: 9 };
const fixed = Object.keys(WIDTHS).find(k => flags.has(k));

export const QX = {
  /** 0 (the shared seam), a width in px, or 'aff'. */
  gap: flags.has('gapaff') ? 'aff' : fixed ? WIDTHS[fixed] : GAP_PX,
  holdPx: !flags.has('world'),
  grow: !flags.has('flatgap'),
  ground: flags.has('dark') ? 'dark' : flags.has('sash') ? 'sash' : 'page',
  tagSash: flags.has('tagsash'),
  names: flags.has('names'),
  inShade: flags.has('inshade'),
  parkOnPan: !flags.has('weavepan') && !flags.has('full'),
  noWeave: flags.has('noweave'),
  scroll: flags.has('scroll'),
  noShade: !flags.has('shade') && !flags.has('inshade') && !flags.has('full'),
  noFolds: !flags.has('folds') && !flags.has('full'),
  straight: !flags.has('wobble') && !flags.has('full'),
};

/** Affinity gap widths in px: close, acquainted, apart (or the quilt's edge). */
const AFF = [1.5, 5, 11];

/** The scale a px width is measured at: the nearest power of two. */
export function gapTier(k) {
  return QX.holdPx ? Math.pow(2, Math.round(Math.log2(k || 1))) : 1;
}

/**
 * How much wider than its own width the gap is cut at a tier: 1 until a
 * lattice cell of `bu` world units, drawn at `tier`, is GAP_GROW_FROM_PX
 * across on screen, then the square root of how far past that it is.
 * Measured on the cell rather than the zoom, because a phone's opening
 * zoom is about twice a desktop's over a cell half the size, and both
 * should open at GAP_PX.
 */
export function gapGrowth(tier, bu) {
  if (!QX.grow || !QX.holdPx || !(bu > 0)) return 1;
  return Math.max(1, Math.pow((bu * tier) / GAP_GROW_FROM_PX, GAP_GROW_EXP));
}

/** Colour of the backing cloth, or null when the page shows through. */
export function backingColour() {
  if (QX.ground === 'dark') return '#23201c';
  if (QX.ground === 'sash') return '#efe6d2';
  return null;
}

/**
 * One category per patch, for colouring. A patch wears several tags and the
 * first is often too specific to form a neighbourhood ("printmaking"), while
 * the most common is too broad to divide anything ("community" is on most of
 * the seed quilt). So: the patch's most-worn tag across this quilt, skipping
 * any tag worn by more than `broad` of all patches unless it has no other.
 */
export function categoriesFor(patches, broad = 0.4) {
  const use = new Map();
  for (const p of patches) for (const t of p.tags || []) use.set(t, (use.get(t) || 0) + 1);
  const cap = Math.max(2, patches.length * broad);
  const out = new Map();
  for (const p of patches) {
    const tags = [...(p.tags || [])].sort((a, b) => use.get(b) - use.get(a));
    out.set(p.id, tags.find(t => use.get(t) <= cap) || tags[0] || null);
  }
  return out;
}

/**
 * How far each tile steps back from each of its four sides, in world units.
 *
 * `tiles` are `{ col, row, size, id }` in lattice coordinates (`id` null for
 * a filler). Returns a Map keyed `col,row` of `{ l, t, r, b }`. A fixed gap
 * is the same on every side, grown for the tier when `bu` (a lattice cell
 * in world units) is given. An affinity gap is decided per boundary segment
 * from the two tiles that share it and averaged along the side, because one
 * side of a big tile can face several neighbours and a block is stretched
 * onto a rectangle: the inset is one number per side.
 */
export function gapInsets(tiles, affinity, k = 1, bu = 0) {
  const tier = gapTier(k);
  const scale = gapGrowth(tier, bu) / tier;
  const out = new Map();
  if (QX.gap !== 'aff') {
    const h = (QX.gap / 2) * scale;
    for (const t of tiles) out.set(`${t.col},${t.row}`, { l: h, t: h, r: h, b: h });
    return out;
  }

  const owners = new Map();
  const claim = (k2, t) => { const o = owners.get(k2); if (o) o.push(t); else owners.set(k2, [t]); };
  const sides = t => ({
    t: Array.from({ length: t.size }, (_, i) => `H${t.col + i},${t.row}`),
    b: Array.from({ length: t.size }, (_, i) => `H${t.col + i},${t.row + t.size}`),
    l: Array.from({ length: t.size }, (_, i) => `V${t.col},${t.row + i}`),
    r: Array.from({ length: t.size }, (_, i) => `V${t.col + t.size},${t.row + i}`),
  });
  for (const t of tiles) for (const keys of Object.values(sides(t))) for (const s of keys) claim(s, t);

  const strength = new Map();
  for (const a of affinity || []) {
    strength.set(a.source + '|' + a.target, a.strength);
    strength.set(a.target + '|' + a.source, a.strength);
  }
  const link = (a, b) => (a.id && b.id && strength.get(a.id + '|' + b.id)) || 0;

  // Relative to this quilt's own adjacent pairs: at or above their median is
  // "close", below it "acquainted", no link at all "apart".
  const seen = new Set(), vals = [];
  for (const o of owners.values()) {
    if (o.length !== 2) continue;
    const key = o[0].id + '|' + o[1].id;
    if (seen.has(key)) continue;
    seen.add(key);
    const s = link(o[0], o[1]);
    if (s > 0) vals.push(s);
  }
  vals.sort((a, b) => a - b);
  const median = vals.length ? vals[Math.floor(vals.length / 2)] : 0;

  for (const t of tiles) {
    const inset = {};
    for (const [side, keys] of Object.entries(sides(t))) {
      let sum = 0;
      for (const s of keys) {
        const other = owners.get(s).find(o => o !== t);
        const str = other ? link(t, other) : 0;
        sum += str <= 0 ? AFF[2] : str < median ? AFF[1] : AFF[0];
      }
      inset[side] = (sum / keys.length / 2) * scale;
    }
    out.set(`${t.col},${t.row}`, inset);
  }
  return out;
}

/**
 * A tile's warp, stepped back from its seams.
 *
 * `base` is the lattice's own warp for the tile, made WITHOUT rotation; the
 * rotation is applied here first, in block space, exactly as the lattice
 * does it, and then the unit square is squeezed into the inset rectangle
 * before the lattice carries it to world space. `span` is the tile's side in
 * world units.
 */
export function insetWarp(base, inset, span, rotation = 0) {
  const l = inset.l / span, t = inset.t / span;
  const w = 1 - l - inset.r / span, h = 1 - t - inset.b / span;
  const rad = (rotation * Math.PI) / 180;
  const cosR = Math.cos(rad), sinR = Math.sin(rad);
  return (u0, v0) => {
    let u = u0, v = v0;
    if (rotation) {
      const dx = u0 - 0.5, dy = v0 - 0.5;
      u = dx * cosR - dy * sinR + 0.5;
      v = dx * sinR + dy * cosR + 0.5;
    }
    return base(l + u * w, t + v * h);
  };
}

const r2 = n => Math.round(n * 100) / 100;

/** `inset`, stepped a further `by` world units in from every side. */
export function deepen(inset, by) {
  return { l: inset.l + by, t: inset.t + by, r: inset.r + by, b: inset.b + by };
}

/**
 * An open run of a tile's sides, walked through its warp the way
 * warpPolygon walks a closed piece. `pts` are block coordinates.
 */
export function warpPolyline(pts, warp, size, quality) {
  let d = '';
  for (let i = 0; i < pts.length - 1; i++) {
    const a = pts[i], b = pts[i + 1];
    const len = Math.hypot(b[0] - a[0], b[1] - a[1]);
    const steps = Math.max(1, Math.round(len * size * quality));
    for (let s = 0; s < steps; s++) {
      const t = s / steps;
      const [x, y] = warp(a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t);
      d += (d ? 'L' : 'M') + r2(x) + ' ' + r2(y);
    }
  }
  const [x, y] = warp(...pts[pts.length - 1]);
  return d + 'L' + r2(x) + ' ' + r2(y);
}

/** The sides of a tile that face the lamp, and the ones that face away. */
export const LIT_SIDES = [[0, 1], [0, 0], [1, 0]];
export const SHADOW_SIDES = [[1, 0], [1, 1], [0, 1]];

/** Even-odd point-in-polygon, for a block piece in unit block space. */
export function insidePolygon(x, y, pts) {
  let inside = false;
  for (let i = 0, j = pts.length - 1; i < pts.length; j = i++) {
    const [xi, yi] = pts[i], [xj, yj] = pts[j];
    if ((yi > y) !== (yj > y) && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}

/**
 * The bevel and raking light drawn inside each tile's edge (?quiltx=inshade).
 * A stroke centred on the edge and clipped to the fabric shows its inner
 * half, so each band is a stroke of half the width along a line stepped in
 * by a quarter of it. The light is the two sides facing the lamp, stepped
 * in by its shift. `bevel` is the bevel depth in quilt units.
 */
export function inShadeLayers(bevel, bevelLayers) {
  return {
    bevel: bevelLayers.map(([mult, alpha]) => ({
      alpha, width: (bevel * 2 * mult) / 2, inset: (bevel * 2 * mult) / 4, chunks: new Map(),
    })),
    off: bevel * 1.1 || 4,
    lit: new Map(),
    shadow: new Map(),
  };
}

/**
 * Re-cut the quilt under a fading copy of itself.
 *
 * A re-cut moves every tile's edge at once, and shown in one frame that
 * reads as the quilt jumping just after it came to rest. So the quilt as it
 * stood is cloned over itself, `recut` rebuilds the real one underneath,
 * and the copy fades away over GAP_FADE_MS. The copy is inert: no ids (so
 * nothing that looks an element up by id can find it, and its own
 * references resolve to the rebuilt quilt's), no pointer events, hidden
 * from assistive technology. A re-cut that arrives while one is still
 * fading takes the old copy away first. With reduced motion it just
 * re-cuts.
 */
export function recutWithFade(node, recut, ms = GAP_FADE_MS) {
  const parent = node?.parentNode;
  const still = typeof window !== 'undefined'
    && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  for (const old of parent?.querySelectorAll(':scope > .quilt-recut-ghost') || []) old.remove();
  if (!parent || still || !(ms > 0)) { recut(); return; }
  const ghost = node.cloneNode(true);
  ghost.removeAttribute('id');
  for (const n of ghost.querySelectorAll('[id]')) n.removeAttribute('id');
  ghost.setAttribute('class', 'quilt-recut-ghost');
  ghost.setAttribute('aria-hidden', 'true');
  ghost.style.pointerEvents = 'none';
  parent.insertBefore(ghost, node.nextSibling);
  recut();
  // Reading the style commits the 1 as the value to fade from; without it
  // both writes land in one style pass and nothing fades.
  void getComputedStyle(ghost).opacity;
  ghost.style.transition = `opacity ${ms}ms ease-out`;
  ghost.style.opacity = '0';
  setTimeout(() => ghost.remove(), ms + 50);
}
