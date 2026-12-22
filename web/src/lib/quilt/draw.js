// SVG drawing helpers for QuiltCanvas: sashing frames, open square, patch tiles,
// and staggered pop-in animation.
import * as d3 from 'd3';
import { textOnColor } from '../quiltTheme.js';
import { isHoverPointer } from '../quiltSupport.js';

/**
 * Draw sashing strips framing each source quilt's region in My Quilt
 * (docs/adr/024), colored by that quilt's own branding color.
 */
export function drawSashing(contentG, groups, bu) {
  if (!groups || groups.length <= 1) return;
  const sashG = contentG.append('g').attr('class', 'sashing');
  for (const gr of groups) {
    const pad = bu * 0.4;
    const x = gr.minCol * bu - pad;
    const y = gr.minRow * bu - pad;
    const w = (gr.maxCol - gr.minCol) * bu + pad * 2;
    const h = (gr.maxRow - gr.minRow) * bu + pad * 2;
    const strokeW = Math.max(5, Math.round(bu * 0.14));

    sashG.append('rect')
      .attr('x', x).attr('y', y).attr('width', w).attr('height', h)
      .attr('fill', 'none')
      .attr('stroke', gr.color)
      .attr('stroke-width', strokeW)
      .attr('rx', strokeW * 1.5)
      .attr('stroke-dasharray', gr.reachable ? null : `${strokeW * 2} ${strokeW * 1.4}`)
      .style('opacity', 0.85);

    // Name tab on the sash's top edge. An unreachable quilt says so
    // right on the frame — the region renders from snapshots.
    const labelText = gr.name + (gr.reachable ? '' : ' · unreachable');
    const tabH = Math.max(20, Math.round(bu * 0.42));
    const fontSize = Math.round(tabH * 0.52);
    const tabW = Math.round(labelText.length * fontSize * 0.62) + tabH;
    const tab = sashG.append('g')
      .attr('transform', `translate(${x + strokeW * 1.5},${y - tabH / 2})`);
    tab.append('rect')
      .attr('width', tabW).attr('height', tabH)
      .attr('rx', tabH / 2)
      .attr('fill', gr.color)
      .style('opacity', gr.reachable ? 1 : 0.7);
    tab.append('text')
      .attr('x', tabW / 2).attr('y', tabH / 2 + 1)
      .attr('text-anchor', 'middle').attr('dominant-baseline', 'central')
      .attr('fill', textOnColor(gr.color))
      .attr('font-size', fontSize)
      .attr('font-weight', 700)
      .attr('font-family', "'Space Grotesk Variable', system-ui, sans-serif")
      .text(labelText);
  }
}

/**
 * The open square (lib/openSquare.js): one more square beside a thin My
 * Quilt's patches, not yet sewn in. No fabric and no seams, a basting line
 * where its edge will be, and what it is for written inside it. A tap
 * opens discovery mode through the parent.
 *
 * It is a link in every sense the reader can reach it by: pointer, touch,
 * and keyboard (focusable, Enter or Space). Drawn above the fabric so a
 * fold or a seam never sits on top of it.
 */
export function drawOpenSquare(contentG, tile, animate, { isGestureMoved, onOpenSquareClick }) {
  const s = tile.pxSize;
  const cx = tile.px + s / 2;
  const cy = tile.py + s / 2;
  const inset = s * 0.07;
  const label = 'Find more patches';

  const g = contentG.append('g')
    .attr('class', 'open-square')
    .attr('transform', `translate(${cx},${cy}) scale(${animate ? 0 : 1})`)
    .style('opacity', animate ? 0 : 1)
    .style('cursor', 'pointer')
    .attr('role', 'link')
    .attr('tabindex', 0)
    .attr('aria-label', label);
  g.append('title').text(label);
  const inner = g.append('g').attr('transform', `translate(${-s / 2},${-s / 2})`);

  inner.append('rect')
    .attr('class', 'open-square-cloth')
    .attr('x', inset).attr('y', inset)
    .attr('width', s - inset * 2).attr('height', s - inset * 2)
    .attr('rx', s * 0.04);

  // A plus, then the words on two lines, centred as one group.
  const words = ['Find more', 'patches'];
  const longest = Math.max(...words.map((w) => w.length));
  const room = (s - inset * 2) * 0.78;
  const fontSize = Math.min(s * 0.11, room / (longest * 0.6));
  const glyph = s * 0.16;
  const gap = s * 0.07;
  const lineH = fontSize * 1.15;
  const blockH = glyph + gap + fontSize + lineH * (words.length - 1);
  const top = s / 2 - blockH / 2;
  const plus = inner.append('g')
    .attr('class', 'open-square-mark')
    .attr('transform', `translate(${s / 2},${top + glyph / 2})`);
  plus.attr('stroke-width', glyph * 0.14);
  plus.append('line').attr('x1', -glyph / 2).attr('x2', glyph / 2).attr('y1', 0).attr('y2', 0);
  plus.append('line').attr('y1', -glyph / 2).attr('y2', glyph / 2).attr('x1', 0).attr('x2', 0);

  const text = inner.append('text')
    .attr('class', 'open-square-label')
    .attr('x', s / 2)
    .attr('y', top + glyph + gap + fontSize * 0.8)
    .attr('text-anchor', 'middle')
    .attr('font-size', fontSize);
  words.forEach((w, i) => {
    text.append('tspan').attr('x', s / 2).attr('dy', i === 0 ? 0 : lineH).text(w);
  });

  const open = () => { if (onOpenSquareClick) onOpenSquareClick(); };
  g.on('click', (event) => {
    // A pan that ended on the square is a pan, not a request to leave.
    if (isGestureMoved()) return;
    // Answered here, so the background-click handler never sees it.
    event.stopPropagation();
    open();
  });
  g.on('keydown', (event) => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      open();
    }
  });

  if (animate) {
    // After the patches have landed: it is the next square, not the first.
    g.transition().delay(750).duration(350)
      .ease(d3.easeBackOut.overshoot(0.6))
      .attr('transform', `translate(${cx},${cy}) scale(1)`)
      .style('opacity', 1);
  }
  return g;
}

/**
 * Render one filler or patch tile group into `contentG`, painting its warped
 * fabric, attaching corner marks, scrim overlay, and interactive listeners.
 */
export function renderPatchTile(contentG, tile, {
  animate,
  interactive,
  centerX,
  centerY,
  weaveChunks,
  clothCtrl,
  cornerMarksCtrl,
  hoverDim,
  tooltipCtrl,
  onPatchHover,
  onPatchClick,
}) {
  const { engageDim, releaseDim } = hoverDim;
  const { showTooltip, moveTooltip, hideTooltip, holdTooltip, tipHeld } = tooltipCtrl;
  const s = tile.pxSize;
  const tileCx = tile.px + s / 2;
  const tileCy = tile.py + s / 2;

  const g = contentG.append('g')
    .attr('class', tile.isFiller ? 'filler' : 'tile')
    .attr('transform', `translate(${tileCx},${tileCy}) scale(${animate ? 0 : 1})`)
    .style('cursor', (!interactive || tile.isFiller) ? 'default' : 'pointer')
    .style('opacity', animate ? 0 : 1);

  // Inner group offset so content draws from top-left.
  const inner = g.append('g').attr('transform', `translate(${-s / 2},${-s / 2})`);
  const dist = Math.sqrt((tileCx - centerX) ** 2 + (tileCy - centerY) ** 2);
  const silhouette = clothCtrl.paintFabric(tile, inner, weaveChunks);

  if (!tile.isFiller) {
    if (interactive) {
      cornerMarksCtrl.registerTile(tile, inner);
    }

    // The scrim this tile takes while another tile is hovered (docs/adr/112).
    const scrim = clothCtrl.getScrimInset(tile.nc, tile.nr);
    inner.append('rect').attr('class', 'overlay')
      .attr('x', scrim ? scrim.l : 0).attr('y', scrim ? scrim.t : 0)
      .attr('width', scrim ? s - scrim.l - scrim.r : s)
      .attr('height', scrim ? s - scrim.t - scrim.b : s)
      .attr('fill', 'transparent')
      .style('pointer-events', 'none');

    if (interactive) {
      g.on('pointerenter', function(event) {
        if (!isHoverPointer(event)) return;
        engageDim(tile.data.id);
        if (onPatchHover) onPatchHover(tile.data);
        if (!tipHeld(event)) showTooltip(tile.data, event.clientX, event.clientY);
      })
      .on('pointermove', function(event) {
        if (!isHoverPointer(event)) return;
        moveTooltip(event.clientX, event.clientY);
      })
      .on('pointerleave', function() {
        releaseDim();
        if (onPatchHover) onPatchHover(null);
        hideTooltip();
      })
      .on('click', function(event) {
        holdTooltip(event);
        if (tile.data.slug) onPatchClick(tile.data.slug, tile.data._source || null);
      });
    }
  }

  return { item: { g, dist, tile }, silhouette };
}

/**
 * Staggered center-out pop-in entrance animation for tiles and shared cloth.
 * Returns the delay in ms before name badges should appear.
 */
export function animateTilesPopIn(tileGroups, clothCtrl, animate) {
  tileGroups.sort((a, b) => a.dist - b.dist);
  const maxDist = tileGroups.length > 0 ? tileGroups[tileGroups.length - 1].dist : 1;
  const totalAnimDuration = 600; // Total stagger window in ms.
  const tileAnimDuration = 350; // Each tile's pop duration.

  if (animate) {
    tileGroups.forEach((item) => {
      const delay = (item.dist / (maxDist || 1)) * totalAnimDuration;
      const s = item.tile.pxSize;
      const cx = item.tile.px + s / 2;
      const cy = item.tile.py + s / 2;

      item.g
        .transition()
        .delay(delay)
        .duration(tileAnimDuration)
        .ease(d3.easeBackOut.overshoot(0.6))
        .attr('transform', `translate(${cx},${cy}) scale(1)`)
        .style('opacity', 1);
    });

    clothCtrl.fadeIn(totalAnimDuration + tileAnimDuration * 0.6, 400);
  }

  return animate ? totalAnimDuration + tileAnimDuration : 0;
}
