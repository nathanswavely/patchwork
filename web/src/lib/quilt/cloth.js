// Shared cloth layers (fabric painting, weave, folds, bevel, doming, seam ink,
// topstitch, binding, backing, and ?quiltx= gap tiers) for QuiltCanvas.
import { paletteForPatch, ghostPalette, colorForTag } from '../quiltTheme.js';
import { blockPieces, getRotation, blockKeyAt } from '../quiltBlocks.js';
import {
  CLOTH, warpPolygon, fabricGrain, bakeWrinkles, bakeWeave, WEAVES, weaveFor,
} from '../quiltCloth.js';
import { OPEN_SQUARE_ID } from '../quiltLayout.js';
import {
  QX, gapInsets, insetWarp, gapTier, backingColour, categoriesFor, recutWithFade,
  deepen, warpPolyline, LIT_SIDES, SHADOW_SIDES, inShadeLayers,
} from '../quiltGap.js';
import { EDGE_STEPS, BEVEL_LAYERS } from '../quiltTuning.js';
import { qxTiles } from '../quiltSupport.js';

export function createClothController({
  getContentG,
  getLattice,
  getTileMap,
  getAffinityData,
  getTransformK,
}) {
  // Cloth layers: rebuilt with the layout, stood down while it moves.
  let clothG = null;
  let weaveG = null;
  let stitchG = null;
  let weaveParked = false;
  let weaveSettleTimer = null;
  // The scale the weave was last tiled at; null until the first move.
  let weaveScale = null;

  // ?quiltx=gap state
  let qxInsets = null;
  let qxOutlines = new Map();
  let qxTier = 1;
  let qxShade = null;
  let qxTierTimer = null;

  function getScrimInset(nc, nr) {
    return qxInsets?.get(`${nc},${nr}`) || null;
  }

  /**
   * Decide every tile's inset before any fabric is cut, and start a fresh
   * set of tile outlines for the cloth to be drawn along (lib/quiltGap.js).
   */
  function qxPrepare(tiles, k = getTransformK()) {
    if (!QX.gap) return;
    const lattice = getLattice();
    qxTier = gapTier(k);
    qxInsets = gapInsets(tiles, getAffinityData(), k, lattice?.bu);
    qxOutlines = new Map();
    qxShade = null;
    if (QX.inShade && !QX.noShade && lattice) {
      qxShade = inShadeLayers(CLOTH.bevel * lattice.bu, BEVEL_LAYERS);
    }
  }

  /** Hold the gap's screen width: re-cut, faded in, when the scale crosses a tier. */
  function qxWatchTier() {
    const lattice = getLattice();
    if (!QX.gap || !QX.holdPx || !lattice) return;
    if (gapTier(getTransformK()) === qxTier) return;
    clearTimeout(qxTierTimer);
    qxTierTimer = setTimeout(() => {
      if (gapTier(getTransformK()) !== qxTier) {
        recutWithFade(getContentG()?.node(), () => rebuildCloth(null, lattice.bu));
      }
    }, 180);
  }

  /**
   * Experiment: the cloth under the gaps. Cut to the true seams, so it is
   * watertight the way the quilt was; the page shows through only where a
   * variant lays no backing at all.
   */
  function drawBacking(contentG, layout) {
    const lattice = getLattice();
    contentG.selectAll('.qx-backing').remove();
    const plain = backingColour();
    if (!plain && !QX.tagSash) return;
    const tiles = qxTiles(layout).filter((t) => t.id);
    const cats = QX.tagSash ? categoriesFor(tiles) : null;
    const byPaint = new Map();
    for (const t of tiles) {
      const cat = cats?.get(t.id);
      const fill = cat ? colorForTag(cat) : (plain || '#8a867c');
      const key = `${lattice.chunkKey(t.col, t.row)}|${fill}`;
      const d = lattice.tilePath(t.col, t.row, t.size);
      const hit = byPaint.get(key);
      if (hit) hit.d += d; else byPaint.set(key, { fill, d });
    }
    const g = contentG.insert('g', ':first-child').attr('class', 'qx-backing')
      .style('pointer-events', 'none');
    for (const { fill, d } of byPaint.values()) {
      g.append('path').attr('d', d).attr('fill', fill)
        .attr('stroke', fill).attr('stroke-width', 1)
        .attr('vector-effect', 'non-scaling-stroke');
    }
  }

  /**
   * Draw one tile's fabric: its block, warped onto the shared lattice.
   *
   * Kept out of the build loop because a filter repacks the quilt, and a tile
   * that lands in a different grid cell has to be re-warped there — its baked
   * edge was cut to fit the seams of the cell it left, and carrying it across
   * by transform would open the very gaps this system exists to close.
   *
   * Returns the tile's outline so the caller can accumulate the quilt's
   * silhouette, and adds this tile's cuts to the weave chunks.
   */
  function paintFabric(tile, inner, weaveChunks) {
    const lattice = getLattice();
    const sz = tile.currentSize;
    const filler = tile.isFiller;
    const fillerIdx = filler ? (parseInt(tile.id.split('-')[1]) || 0) : 0;
    const palette = filler
      ? ghostPalette(fillerIdx)
      : paletteForPatch(tile.data.id, tile.data.appearance);
    const appearance = filler ? { block: blockKeyAt(fillerIdx) } : tile.data.appearance;
    const patchId = filler ? tile.id : tile.data.id;
    const rotation = filler ? 0 : getRotation(tile.data.id, tile.data.appearance);

    // The block stretches onto the lattice rather than being drawn square and
    // clipped. Clipping leaves the fabric short wherever a seam bows outward
    // — measured at 23% of the tile boundary uncovered — and the clip path
    // itself was one masking operation per tile, on every frame.
    // The same stretch, onto an inset of the tile: the gap (lib/quiltGap.js).
    const qxInset = QX.gap
      ? (qxInsets?.get(`${tile.nc},${tile.nr}`) || { l: 0, t: 0, r: 0, b: 0 })
      : null;
    const warp = qxInset
      ? insetWarp(lattice.makeWarp(tile.nc, tile.nr, sz, 0), qxInset, sz * lattice.bu, rotation)
      : lattice.makeWarp(tile.nc, tile.nr, sz, rotation);
    const pieces = blockPieces(patchId, palette, appearance);

    // Batch by fabric within the tile: pieces cut from one fabric become one
    // path, so an edge interior to that fabric stops being an edge — and the
    // seal stroke below is paid once per fabric rather than once per piece.
    const byFabric = new Map();
    for (const piece of pieces) {
      const d = warpPolygon(piece.pts, warp, sz, EDGE_STEPS);
      byFabric.set(piece.fill, (byFabric.get(piece.fill) || '') + d);
      if (!filler && weaveChunks && !QX.noWeave) {
        const wi = weaveFor(piece.fill);
        const key = `${lattice.chunkKey(tile.nc, tile.nr)}|${wi}`;
        const cut = weaveChunks.get(key);
        if (cut) cut.d += d;
        else weaveChunks.set(key, { wi, grain: fabricGrain(piece.fill), d });
      }
    }

    inner.selectAll('.fabric').remove();
    // Warped geometry is in world coordinates; this group carries it back
    // into the tile-local space the corner marks are anchored in.
    const blockG = inner.insert('g', ':first-child')
      .attr('class', 'fabric')
      .attr('transform', `translate(${-tile.px},${-tile.py})`);
    if (filler) blockG.attr('opacity', 0.15);
    for (const [fill, d] of byFabric) {
      blockG.append('path')
        .attr('d', d)
        .attr('fill', fill)
        // Two fabrics meeting each cover part of the boundary pixel, so the
        // ground shows through the remainder and draws a hairline grid over
        // the block. Growing each fill by half a non-scaling stroke of its
        // own colour closes it at any zoom.
        .attr('stroke', fill)
        .attr('stroke-width', 1)
        .attr('stroke-linejoin', 'round')
        .attr('vector-effect', 'non-scaling-stroke');
    }

    if (qxInset) {
      const span = sz * lattice.bu;
      inner.select('.overlay')
        .attr('x', qxInset.l).attr('y', qxInset.t)
        .attr('width', span - qxInset.l - qxInset.r)
        .attr('height', span - qxInset.t - qxInset.b);
      const edge = insetWarp(lattice.makeWarp(tile.nc, tile.nr, sz, 0), qxInset, sz * lattice.bu, 0);
      const outline = warpPolygon([[0, 0], [1, 0], [1, 1], [0, 1]], edge, sz, EDGE_STEPS);
      if (!filler) {
        const ck = lattice.chunkKey(tile.nc, tile.nr);
        qxOutlines.set(ck, (qxOutlines.get(ck) || '') + outline);
        if (qxShade) {
          const base = lattice.makeWarp(tile.nc, tile.nr, sz, 0);
          const add = (map, d) => map.set(ck, (map.get(ck) || '') + d);
          const square = [[0, 0], [1, 0], [1, 1], [0, 1]];
          qxShade.bevel.forEach((layer) => {
            add(layer.chunks, warpPolygon(square,
              insetWarp(base, deepen(qxInset, layer.inset), span, 0), sz, EDGE_STEPS));
          });
          const dome = insetWarp(base, deepen(qxInset, qxShade.off), span, 0);
          add(qxShade.lit, warpPolyline(LIT_SIDES, dome, sz, EDGE_STEPS));
          add(qxShade.shadow, warpPolyline(SHADOW_SIDES, dome, sz, EDGE_STEPS));
        }
      }
      return outline;
    }
    return lattice.tilePath(tile.nc, tile.nr, sz);
  }

  /**
   * Re-cut every visible tile against the layout it just landed in, then
   * rebuild the cloth over it.
   */
  function rebuildCloth(layout, bu) {
    const contentG_ref = getContentG();
    const lattice = getLattice();
    const tileMap = getTileMap();
    if (!contentG_ref || !lattice) return;
    const weaveChunks = new Map();
    let silhouette = '';
    const placed = [];
    if (QX.gap) {
      qxPrepare([...tileMap.values()]
        .filter((item) => item.visible && !item.tile.isOpen)
        .map((item) => ({
          col: item.tile.nc, row: item.tile.nr, size: item.tile.currentSize,
          id: item.tile.isFiller ? null : item.tile.data?.id,
        })));
    }
    for (const [, item] of tileMap) {
      if (!item.visible || item.tile.isOpen) continue;
      const inner = item.g.select('g');
      if (inner.empty()) continue;
      silhouette += paintFabric(item.tile, inner, weaveChunks);
      placed.push({
        gridPos: { col: item.tile.nc, row: item.tile.nr },
        currentSize: item.tile.currentSize,
        data: item.tile.data,
        isFiller: item.tile.isFiller,
      });
    }
    if (!placed.length) {
      if (clothG) clothG.style('display', 'none');
      return;
    }
    let maxCol = 0;
    let maxRow = 0;
    for (const t of placed) {
      maxCol = Math.max(maxCol, t.gridPos.col + t.currentSize);
      maxRow = Math.max(maxRow, t.gridPos.row + t.currentSize);
    }
    buildCloth(contentG_ref, { tiles: placed, minCol: 0, minRow: 0, maxCol, maxRow },
      silhouette, weaveChunks, bu);
    tileMap.get(OPEN_SQUARE_ID)?.g.raise();
    // Clear opacity as well as display: a rebuild can land mid-way through
    // the intro fade, and inheriting a half-finished value would leave the
    // quilt wearing no cloth with nothing left to finish the transition.
    if (clothG) clothG.style('display', null).style('opacity', null);
  }

  /**
   * Everything above the fabric: the weave, the folds, and the seam ink.
   *
   * All of it is shared between tiles rather than owned by any one of them,
   * which is the point — a seam is a property of a boundary, a fold spans the
   * whole quilt, and a weave belongs to a fabric. Each layer is split into
   * spatial chunks so its paths carry bounding boxes small enough to be
   * skipped when they scroll off screen.
   */
  function buildCloth(contentG, layout, silhouette, weaveChunks, bu) {
    const lattice = getLattice();
    contentG.selectAll('.cloth, .cloth-defs').remove();
    // The cloth sits above every tile and covers the whole quilt — painted
    // elements hit-test by default, so pointer-events: none keeps tiles reachable.
    clothG = contentG.append('g')
      .attr('class', 'cloth')
      .style('pointer-events', 'none');
    weaveG = null;

    const cols = layout.maxCol - layout.minCol;
    const rows = layout.maxRow - layout.minRow;
    // The open square is not sewn in, so it takes no seams.
    const seams = QX.gap
      ? { chunks: qxOutlines, outer: new Map() }
      : lattice.seamGeometry(
        layout.tiles.filter(t => !t.isOpen).map((t) => ({
          col: t.gridPos.col - layout.minCol,
          row: t.gridPos.row - layout.minRow,
          size: t.currentSize,
        })),
      );

    let qxClip = null;
    if (QX.gap) drawBacking(contentG, layout);
    if (QX.gap && !qxShade && !QX.noShade) {
      qxClip = `pw-qxclip-${Math.round(bu)}-${cols}x${rows}`;
      contentG.append('defs').attr('class', 'cloth-defs')
        .append('clipPath').attr('id', qxClip)
        .append('path').attr('d', silhouette);
    }

    /** One stroke layer, one path per chunk. */
    const strokeChunks = (parent, chunks, attrs) => {
      for (const d of chunks.values()) {
        const path = parent.append('path').attr('d', d).attr('fill', 'none');
        for (const [k, v] of Object.entries(attrs)) path.attr(k, v);
      }
    };

    // --- Weave ---
    if (weaveChunks.size) {
      const defs = contentG.append('defs').attr('class', 'cloth-defs');
      for (let wi = 0; wi < WEAVES; wi++) {
        const scale = CLOTH.weaveScale * bu;
        defs.append('pattern')
          .attr('id', `pw-weave-${wi}`)
          .attr('width', scale).attr('height', scale)
          .attr('patternUnits', 'userSpaceOnUse')
          .attr('patternTransform', `rotate(${wi * 31})`)
          .append('image')
          .attr('href', bakeWeave(wi))
          .attr('width', scale).attr('height', scale)
          .attr('preserveAspectRatio', 'none');
      }
      weaveG = clothG.append('g').attr('class', 'weave');
      for (const cut of weaveChunks.values()) {
        weaveG.append('path')
          .attr('d', cut.d)
          .attr('fill', `url(#pw-weave-${cut.wi})`)
          .attr('opacity', CLOTH.weaveDepth * cut.grain);
      }
    }

    // --- Folds ---
    if (CLOTH.wrinkleAmt > 0 && cols > 0 && rows > 0 && !QX.noFolds) {
      const maskId = `pw-quiltmask-${Math.round(bu)}-${cols}x${rows}`;
      contentG.append('defs').attr('class', 'cloth-defs')
        .append('clipPath').attr('id', maskId)
        .append('path').attr('d', silhouette);
      clothG.append('g').attr('clip-path', `url(#${maskId})`)
        .append('image')
        .attr('href', bakeWrinkles(cols, rows))
        .attr('x', 0).attr('y', 0)
        .attr('width', cols * bu).attr('height', rows * bu)
        .attr('preserveAspectRatio', 'none');
    }

    // --- Bevel and puff ---
    if (CLOTH.bevel > 0 && !QX.noShade) {
      const lip = CLOTH.bevel * bu * 2;
      const bevelG = clothG.append('g').attr('class', 'bevel');
      if (qxClip) bevelG.attr('clip-path', `url(#${qxClip})`);
      const shade = (alpha) =>
        `rgba(var(--lt-seam-shade), calc(${(alpha * (1 + CLOTH.puff * 2)).toFixed(3)} * var(--lt-seam-shade-gain)))`;
      if (qxShade) {
        for (const layer of qxShade.bevel) {
          strokeChunks(bevelG, layer.chunks, {
            stroke: shade(layer.alpha),
            'stroke-width': layer.width.toFixed(2),
            'stroke-linejoin': 'miter',
          });
        }
      } else for (const [mult, alpha] of BEVEL_LAYERS) {
        strokeChunks(bevelG, seams.chunks, {
          stroke: shade(alpha),
          'stroke-width': (lip * mult).toFixed(2),
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
        });
      }
    }

    // --- Doming ---
    if (CLOTH.lightAmt > 0 && !QX.noShade) {
      const off = CLOTH.bevel * bu * 1.1 || 4;
      const domeG = clothG.append('g').attr('class', 'doming');
      if (qxClip) domeG.attr('clip-path', `url(#${qxClip})`);
      for (const [shift, colour, weight] of [
        [off, '255,252,244', 1],
        [-off, 'var(--lt-seam-shadow)', 'var(--lt-seam-shadow-gain)'],
      ]) {
        const stroke = `rgba(${colour}, calc(${(CLOTH.lightAmt * 1.7).toFixed(3)} * ${weight}))`;
        if (qxShade) {
          strokeChunks(domeG, shift > 0 ? qxShade.lit : qxShade.shadow, {
            stroke,
            'stroke-width': (off * 1.6).toFixed(2),
            'stroke-linejoin': 'miter',
          });
          continue;
        }
        strokeChunks(domeG, seams.chunks, {
          stroke,
          'stroke-width': (off * 1.6).toFixed(2),
          transform: `translate(${shift.toFixed(2)},${shift.toFixed(2)})`,
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
        });
      }
    }

    // --- Seam ink ---
    const seamG = clothG.append('g').attr('class', 'seam');
    const k = getTransformK();
    if (CLOTH.ridge > 0) {
      strokeChunks(seamG, seams.chunks, {
        stroke: 'var(--lt-seam-ridge)',
        'stroke-width': CLOTH.seamW,
        'vector-effect': 'non-scaling-stroke',
        'stroke-linecap': 'round',
        transform: `translate(${CLOTH.ridge / k},${CLOTH.ridge / k})`,
        'data-ridge': '1',
      });
    }
    strokeChunks(seamG, seams.chunks, {
      stroke: 'var(--lt-seam-ink)',
      'stroke-width': CLOTH.seamW,
      'vector-effect': 'non-scaling-stroke',
      'stroke-linecap': 'round',
      'stroke-linejoin': 'round',
    });

    // Topstitch and binding: detail that only exists above their tiers.
    stitchG = clothG.append('g').attr('class', 'topstitch');
    strokeChunks(stitchG, seams.chunks, {
      stroke: 'var(--lt-seam-stitch)',
      'stroke-width': 1,
      'vector-effect': 'non-scaling-stroke',
      'stroke-dasharray': '4 4',
      'stroke-linecap': 'round',
    });

    strokeChunks(clothG.append('g').attr('class', 'binding'), seams.outer, {
      stroke: 'var(--lt-seam-ink)',
      'stroke-width': CLOTH.seamW * 4,
      'vector-effect': 'non-scaling-stroke',
      'stroke-linecap': 'square',
      opacity: 0.9,
    });

    applyClothTiers();
  }

  /** The detail that only exists close up. */
  function applyClothTiers() {
    const k = getTransformK() || 1;
    if (stitchG) stitchG.style('display', k >= CLOTH.stitchFrom ? null : 'none');
    if (weaveG && !weaveParked) {
      weaveG.style('display', k >= CLOTH.weaveFrom ? null : 'none');
    }
  }

  /** Stand down weave pattern fills during zoom/pan so the GPU doesn't re-tile every frame. */
  function parkWeaveDuringZoom() {
    if (!weaveG) return;
    const k = getTransformK() || 1;
    if (weaveScale === null) weaveScale = k;
    if (k === weaveScale && !QX.parkOnPan) return;
    weaveScale = k;
    if (!weaveParked) {
      weaveParked = true;
      weaveG.style('transition', null).style('display', 'none');
    }
    clearTimeout(weaveSettleTimer);
    if (QX.parkOnPan) return;
    settleWeave();
  }

  function restoreWeaveAfterGesture() {
    if (!QX.parkOnPan || !weaveParked) return;
    clearTimeout(weaveSettleTimer);
    settleWeave();
  }

  function settleWeave() {
    weaveSettleTimer = setTimeout(() => {
      weaveParked = false;
      const g = weaveG;
      if (!g) return;
      const fade = !window.matchMedia('(prefers-reduced-motion: reduce)').matches;
      if (fade) g.style('transition', null).style('opacity', 0);
      applyClothTiers();
      if (fade) {
        // Reading the style commits the 0 as the value to fade from;
        // without it both writes land in one style pass and nothing fades.
        void getComputedStyle(g.node()).opacity;
        g.style('transition', `opacity ${CLOTH.weaveFadeMs}ms ease-out`).style('opacity', 1);
      }
    }, CLOTH.weaveSettleMs);
  }

  /** The ridge offset is measured in screen pixels, so it tracks the scale. */
  function updateSeamRidge() {
    if (!clothG) return;
    const o = (CLOTH.ridge / (getTransformK() || 1)).toFixed(3);
    clothG.selectAll('[data-ridge]').attr('transform', `translate(${o},${o})`);
  }

  function hideForTransition() {
    if (clothG) clothG.style('display', 'none');
  }

  function fadeIn(delayMs, durationMs) {
    if (!clothG) return;
    clothG.style('opacity', 0)
      .transition()
      .delay(delayMs)
      .duration(durationMs)
      .style('opacity', 1);
  }

  function destroy() {
    clearTimeout(weaveSettleTimer);
    clearTimeout(qxTierTimer);
    weaveSettleTimer = null;
    qxTierTimer = null;
  }

  return {
    getScrimInset,
    qxPrepare,
    qxWatchTier,
    paintFabric,
    rebuildCloth,
    buildCloth,
    applyClothTiers,
    parkWeaveDuringZoom,
    restoreWeaveAfterGesture,
    updateSeamRidge,
    hideForTransition,
    fadeIn,
    destroy,
  };
}
