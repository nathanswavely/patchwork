// Scene build and filter/search relayout transitions for QuiltCanvas.
import * as d3 from 'd3';
import { createLattice } from '../quiltCloth.js';
import { quiltLayout, OPEN_SQUARE_ID } from '../quiltLayout.js';
import { QX } from '../quiltGap.js';
import { ZOOM_MIN, ZOOM_MAX } from '../quiltTuning.js';
import { qxTiles, computeBaseUnit } from '../quiltSupport.js';
import { createScrollPan } from '../quiltScrollPan.js';
import { composeGroupLayouts } from '../quiltRegions.js';
import {
  computeVisibleTilesBounds, computeFitView, computeFitTransform, computeCenterOffset,
} from './camera.js';
import { appendMarkShadowDefs } from './cornerMarks.js';
import { drawSashing, drawOpenSquare, renderPatchTile, animateTilesPopIn } from './draw.js';

/**
 * Build the SVG quilt scene inside `containerEl`, attach D3 zoom and scrollPan,
 * fit to viewport, and return scene handles for QuiltCanvas.
 */
export function buildQuiltScene({
  containerEl,
  labelsEl,
  vw,
  vh,
  treeData,
  affinityData,
  groupsMeta,
  insetRight,
  insetTop,
  interactive,
  animate,
  wantsOpenSquare,
  existingScrollPan,
  clothCtrl,
  cornerMarksCtrl,
  hoverDim,
  tooltipCtrl,
  labelsCtrl,
  onPatchHover,
  onPatchClick,
  onBackgroundClick,
  onOpenSquareClick,
  onZoomEvent,
  getTransform,
  setTransform,
  setLattice,
  setBaseUnit,
  setCanvasOffset,
  setPlacedTiles,
  setTileMap,
}) {
  let quiltGestureMoved = false;
  const isGestureMoved = () => quiltGestureMoved;

  d3.select(containerEl).selectAll(':scope > svg').remove();

  const allChildren = treeData.children;
  const bu = computeBaseUnit(vw, vh, allChildren.length, insetRight);
  setBaseUnit(bu);

  const openSquare = wantsOpenSquare();
  const layout = groupsMeta
    ? composeGroupLayouts(groupsMeta, new Map([['home', affinityData]]), null, { openSquare })
    : quiltLayout(allChildren, affinityData, undefined, { openSquare });
  setLattice(createLattice(bu));

  const pixelTiles = layout.tiles.map((t) => ({
    ...t,
    nc: t.gridPos.col - layout.minCol,
    nr: t.gridPos.row - layout.minRow,
    px: (t.gridPos.col - layout.minCol) * bu,
    py: (t.gridPos.row - layout.minRow) * bu,
    pxSize: t.currentSize * bu,
  }));

  // Work out the opening fit scale before any fabric is cut.
  const bounds = computeVisibleTilesBounds(pixelTiles);
  const fit = computeFitView({ bounds, vw, vh, insetRight, insetTop, baseUnit: bu });
  clothCtrl.qxPrepare(qxTiles(layout), fit ? fit.k : getTransform().k);

  const { totalW, totalH, oX, oY } = computeCenterOffset(layout, bu, vw, vh, insetRight);
  setCanvasOffset(oX, oY);

  const centerX = totalW / 2;
  const centerY = totalH / 2;

  const svg = d3.select(containerEl).append('svg')
    .attr('width', vw).attr('height', vh);

  const zoomG = svg.append('g');
  let scrollPan = existingScrollPan;
  if (QX.scroll && interactive && scrollPan?.container !== containerEl) {
    scrollPan = createScrollPan(containerEl, labelsEl, {
      onScrolled: (t) => { setTransform(t); labelsCtrl.updateLabels(); },
    });
  }
  scrollPan?.attach(svg.node(), zoomG.node(), { x: oX, y: oY, w: totalW, h: totalH });

  const contentG = zoomG.append('g').attr('transform', `translate(${oX},${oY})`);
  drawSashing(contentG, layout.groups, bu);

  const tileGroups = [];
  let openItem = null;
  cornerMarksCtrl.reset();
  if (interactive) appendMarkShadowDefs(contentG);

  const weaveChunks = new Map();
  let quiltSilhouette = '';

  for (const tile of pixelTiles) {
    if (tile.isOpen) {
      openItem = {
        g: drawOpenSquare(contentG, tile, animate, { isGestureMoved, onOpenSquareClick }),
        tile,
        visible: true,
      };
      continue;
    }
    const { item, silhouette } = renderPatchTile(contentG, tile, {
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
    });
    quiltSilhouette += silhouette;
    tileGroups.push(item);
  }

  clothCtrl.buildCloth(contentG, layout, quiltSilhouette, weaveChunks, bu);
  if (openItem) openItem.g.raise();

  const labelsDelay = animateTilesPopIn(tileGroups, clothCtrl, animate);

  const tileMap = new Map();
  for (const item of tileGroups) {
    const id = item.tile.isFiller ? item.tile.id : item.tile.data.id;
    item.visible = true;
    tileMap.set(id, item);
  }
  if (openItem) tileMap.set(openItem.tile.id, openItem);
  setTileMap(tileMap);

  setTimeout(() => {
    setPlacedTiles([...tileMap.values()]
      .filter((item) => !item.tile.isFiller && item.visible)
      .map((item) => item.tile));
    labelsCtrl.updateLabels();
    if (labelsEl) {
      labelsEl.style.transition = 'opacity 300ms ease';
      labelsEl.style.opacity = '1';
    }
  }, labelsDelay);

  // --- ZOOM ---
  const zoomBehavior = d3.zoom()
    .scaleExtent([ZOOM_MIN, ZOOM_MAX])
    .filter((event) => event.type !== 'dblclick' && (!scrollPan || scrollPan.allows(event)))
    .on('start', () => { quiltGestureMoved = false; })
    .on('end', () => {
      labelsEl?.style.removeProperty('--lt-layer-backdrop');
      if (scrollPan?.commit()) {
        cornerMarksCtrl.updateCornerMarks();
        clothCtrl.updateSeamRidge();
        clothCtrl.applyClothTiers();
        clothCtrl.qxWatchTier();
      }
      clothCtrl.restoreWeaveAfterGesture();
    })
    .on('zoom', (event) => {
      if (!quiltGestureMoved) {
        labelsEl?.style.setProperty('--lt-layer-backdrop', 'none');
      }
      quiltGestureMoved = true;
      const scaled = event.transform.k !== getTransform().k;
      const next = scrollPan
        ? scrollPan.apply(event.transform)
        : (zoomG.attr('transform', event.transform), event.transform);
      setTransform(next);
      labelsCtrl.updateLabels();
      if (scaled && !scrollPan?.previewing) {
        cornerMarksCtrl.updateCornerMarks();
        clothCtrl.updateSeamRidge();
        clothCtrl.applyClothTiers();
        clothCtrl.qxWatchTier();
      }
      clothCtrl.parkWeaveDuringZoom();
      onZoomEvent(event);
    });

  const svgSelection = scrollPan ? d3.select(containerEl) : svg;
  if (interactive) {
    svgSelection.call(zoomBehavior);
    svg.on('click', (event) => {
      if (quiltGestureMoved) return;
      if (event.target.closest?.('g.tile')) return;
      if (onBackgroundClick) onBackgroundClick();
    });
  }

  if (fit) {
    const { tx, ty, k } = computeFitTransform({ fit, offsetX: oX, offsetY: oY, vw, vh, insetTop });
    svgSelection.call(zoomBehavior.transform, d3.zoomIdentity.translate(tx, ty).scale(k));
  }

  cornerMarksCtrl.updateCornerMarks();

  return { contentG, svgSelection, zoomBehavior, scrollPan, tileMap, isGestureMoved };
}

/**
 * Repack and animate visible tiles when filters or search change.
 */
export function runRelayout({
  ids,
  treeData,
  affinityData,
  groupsMeta,
  tileMap,
  baseUnit,
  insetRight,
  insetTop,
  contentG,
  svgSelection,
  zoomBehavior,
  labelsEl,
  wantsOpenSquare,
  isGestureMoved,
  onOpenSquareClick,
  getContainerSize,
  setLattice,
  setCanvasOffset,
  setPlacedTiles,
  clothCtrl,
  labelsCtrl,
}) {
  if (groupsMeta) {
    runRelayoutGrouped({ ids, tileMap, labelsEl, setPlacedTiles, labelsCtrl });
    return;
  }
  const allChildren = treeData.children;
  const showAll = ids.size === allChildren.length;

  if (showAll) {
    let allVisible = true;
    for (const [, item] of tileMap) {
      if (!item.tile.isFiller && !item.visible) { allVisible = false; break; }
    }
    if (allVisible) return;
  }

  const filteredChildren = showAll ? allChildren : allChildren.filter((c) => ids.has(c.id));

  if (labelsEl) labelsEl.style.opacity = '0';
  clothCtrl.hideForTransition();

  if (filteredChildren.length === 0) {
    for (const [, item] of tileMap) {
      if (item.visible) {
        const s = item.tile.pxSize;
        const cx = item.tile.px + s / 2;
        const cy = item.tile.py + s / 2;
        item.g.transition().duration(250).ease(d3.easeBackIn.overshoot(0.5))
          .attr('transform', `translate(${cx},${cy}) scale(0)`)
          .style('opacity', 0);
        item.visible = false;
      }
    }
    setTimeout(() => { setPlacedTiles([]); labelsCtrl.updateLabels(); }, 300);
    return;
  }

  const fixedSizes = new Map();
  for (const [id, item] of tileMap) {
    if (!item.tile.isFiller) {
      fixedSizes.set(id, item.tile.currentSize);
    }
  }

  const bu = baseUnit;
  setLattice(createLattice(bu));
  // The open square answers the whole quilt only: a narrowed quilt is a
  // question about the patches already here, not one more to add.
  const layout = quiltLayout(filteredChildren, affinityData, fixedSizes,
    { openSquare: showAll && wantsOpenSquare() });

  const newPosMap = new Map();
  for (const t of layout.tiles) {
    if (t.isFiller) continue;
    newPosMap.set(t.data.id, {
      nc: t.gridPos.col - layout.minCol,
      nr: t.gridPos.row - layout.minRow,
      px: (t.gridPos.col - layout.minCol) * bu,
      py: (t.gridPos.row - layout.minRow) * bu,
    });
  }

  const { vw, vh } = getContainerSize();
  const { oX: newOX, oY: newOY } = computeCenterOffset(layout, bu, vw, vh, insetRight);
  const dur = 500;

  if (contentG) {
    contentG.transition().duration(dur).ease(d3.easeCubicInOut)
      .attr('transform', `translate(${newOX},${newOY})`);
  }
  setCanvasOffset(newOX, newOY);

  // The open square is redrawn rather than slid.
  const openTile = layout.tiles.find((t) => t.isOpen);
  const oldOpen = tileMap.get(OPEN_SQUARE_ID);
  if (oldOpen) {
    oldOpen.g.transition().duration(200).style('opacity', 0).remove();
    tileMap.delete(OPEN_SQUARE_ID);
  }
  if (openTile && contentG) {
    const nc = openTile.gridPos.col - layout.minCol;
    const nr = openTile.gridPos.row - layout.minRow;
    const tile = { ...openTile, nc, nr, px: nc * bu, py: nr * bu, pxSize: openTile.currentSize * bu };
    const g = drawOpenSquare(contentG, tile, false, { isGestureMoved, onOpenSquareClick });
    g.style('opacity', 0).transition().delay(dur).duration(300).style('opacity', 1);
    tileMap.set(OPEN_SQUARE_ID, { g, tile, visible: true });
  }

  for (const [id, item] of tileMap) {
    if (item.tile.isOpen) continue;
    if (item.tile.isFiller) {
      if (item.visible) {
        const s = item.tile.pxSize;
        const cx = item.tile.px + s / 2;
        const cy = item.tile.py + s / 2;
        item.g.transition().duration(200)
          .attr('transform', `translate(${cx},${cy}) scale(0)`)
          .style('opacity', 0);
        item.visible = false;
      }
      continue;
    }

    const newPos = newPosMap.get(id);
    if (newPos && item.visible) {
      const s = item.tile.pxSize;
      const newCx = newPos.px + s / 2;
      const newCy = newPos.py + s / 2;
      item.g.transition().duration(dur).ease(d3.easeCubicInOut)
        .attr('transform', `translate(${newCx},${newCy}) scale(1)`)
        .style('opacity', 1);
      item.tile.nc = newPos.nc;
      item.tile.nr = newPos.nr;
      item.tile.px = newPos.px;
      item.tile.py = newPos.py;
    } else if (newPos && !item.visible) {
      const s = item.tile.pxSize;
      const newCx = newPos.px + s / 2;
      const newCy = newPos.py + s / 2;
      item.g.attr('transform', `translate(${newCx},${newCy}) scale(0)`).style('opacity', 0);
      item.g.transition().delay(200).duration(300).ease(d3.easeBackOut.overshoot(0.6))
        .attr('transform', `translate(${newCx},${newCy}) scale(1)`)
        .style('opacity', 1);
      item.tile.nc = newPos.nc;
      item.tile.nr = newPos.nr;
      item.tile.px = newPos.px;
      item.tile.py = newPos.py;
      item.visible = true;
    } else if (!newPos && item.visible) {
      const s = item.tile.pxSize;
      const cx = item.tile.px + s / 2;
      const cy = item.tile.py + s / 2;
      item.g.transition().duration(250).ease(d3.easeBackIn.overshoot(0.5))
        .attr('transform', `translate(${cx},${cy}) scale(0)`)
        .style('opacity', 0);
      item.visible = false;
    }
  }

  const bounds = computeVisibleTilesBounds(tileMap.values(), { checkVisible: true });
  if (bounds && svgSelection && zoomBehavior) {
    const fit = computeFitView({ bounds, vw, vh, insetRight, insetTop, baseUnit });
    const { tx, ty, k } = computeFitTransform({ fit, offsetX: newOX, offsetY: newOY, vw, vh, insetTop });
    const targetTransform = d3.zoomIdentity.translate(tx, ty).scale(k);
    svgSelection.transition('zoomFit').duration(dur).ease(d3.easeCubicInOut)
      .call(zoomBehavior.transform, targetTransform);
  }

  setTimeout(() => {
    clothCtrl.rebuildCloth(layout, bu);
    setPlacedTiles([...tileMap.values()]
      .filter((item) => !item.tile.isFiller && item.visible)
      .map((item) => item.tile));
    labelsCtrl.updateLabels();
    if (labelsEl) {
      labelsEl.style.transition = 'opacity 300ms ease';
      labelsEl.style.opacity = '1';
    }
  }, dur + 100);
}

/**
 * Simplified relayout for region mode: no repack, tiles keep their
 * positions inside their sashing frames.
 */
export function runRelayoutGrouped({ ids, tileMap, labelsEl, setPlacedTiles, labelsCtrl }) {
  if (labelsEl) labelsEl.style.opacity = '0';
  for (const [id, item] of tileMap) {
    if (item.tile.isFiller) continue;
    const show = ids.has(id);
    const s = item.tile.pxSize;
    const cx = item.tile.px + s / 2;
    const cy = item.tile.py + s / 2;
    if (show && !item.visible) {
      item.g.transition().duration(300).ease(d3.easeBackOut.overshoot(0.6))
        .attr('transform', `translate(${cx},${cy}) scale(1)`)
        .style('opacity', 1);
      item.visible = true;
    } else if (!show && item.visible) {
      item.g.transition().duration(250).ease(d3.easeBackIn.overshoot(0.5))
        .attr('transform', `translate(${cx},${cy}) scale(0)`)
        .style('opacity', 0);
      item.visible = false;
    }
  }
  setTimeout(() => {
    setPlacedTiles([...tileMap.values()]
      .filter((item) => !item.tile.isFiller && item.visible)
      .map((item) => item.tile));
    labelsCtrl.updateLabels();
    if (labelsEl) {
      labelsEl.style.transition = 'opacity 300ms ease';
      labelsEl.style.opacity = '1';
    }
  }, 400);
}
