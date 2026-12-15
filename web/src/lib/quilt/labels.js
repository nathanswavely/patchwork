// Name badges (DOM overlay), badge font measurement, collision layout,
// badge drag/pinch gestures, and ?quiltx=names captions for QuiltCanvas.
import { measureShapes } from '../badgeMeasure.js';
import {
  LABEL_MIN_PX, LABEL_KEEP_PX, LABEL_TEXT_EM, LABEL_MAX_LINES,
  LABEL_GAP, LABEL_KEEP_GAP, LABEL_ROOMY_PX,
} from '../quiltTuning.js';
import { QX } from '../quiltGap.js';
import { touchById, touchDistance, isHoverPointer } from '../quiltSupport.js';
import { createMotifElement, motifKeyForPatch } from '../patchIcons.js';

const TAP_SLOP = 10; // px of travel still forgiven as a tap
const DRAG_SLOP = 4; // a mouse is steadier than a finger — commit sooner

export function createLabelsController({
  getLabelsEl,
  getContainerEl,
  getFrameSize,
  getTransform,
  getCanvasOffset,
  getPlacedTiles,
  getTileMap,
  getShowLabels,
  getSelectedSlug,
  getRole,
  getScrollPan,
  panQuiltBy,
  zoomQuiltBy,
  getOnPatchClick,
  getOnPatchHover,
  hoverDim,
  tooltipCtrl,
  cornerMarksCtrl,
}) {
  const { engageDim, releaseDim } = hoverDim;
  const { showTooltip, moveTooltip, hideTooltip, holdTooltip, tipHeld } = tooltipCtrl;
  const onPatchHover = (patch) => { const cb = getOnPatchHover(); if (cb) cb(patch); };
  const onPatchClick = (slug, source) => { getOnPatchClick()(slug, source); };

  // Measured badge shapes, cached per name.
  let measureCtx = null;
  const measureCache = new Map();
  let labelType = null;

  let labeledPatchIds = new Set();
  // Map of patch ID → the badge element on screen for it, so a pan moves badges
  // instead of rebuilding them (see updateLabels).
  let labelEls = new Map();
  // ?quiltx=names caption elements
  const qxCaptions = new Map();

  // Label drag/pinch gesture state.
  let labelGesture = null;
  let labelGestureMoved = false;
  // Badges owed to a live touch sequence — one per finger that landed on one.
  let labelHoldovers = new Set();

  function syncMotifMarks(before) {
    cornerMarksCtrl.syncMotifMarks(before, labeledPatchIds);
  }

  /**
   * The badge's own computed type and box, read from a throwaway element
   * wearing the class rather than restated here.
   */
  function badgeType() {
    if (labelType) return labelType;
    const probe = document.createElement('div');
    probe.className = 'patch-label';
    probe.style.cssText = 'position:absolute;left:-9999px;top:-9999px;visibility:hidden';
    const motifProbe = document.createElement('span');
    motifProbe.className = 'label-motif';
    probe.appendChild(motifProbe);
    document.body.appendChild(probe);
    const cs = getComputedStyle(probe);
    const ms = getComputedStyle(motifProbe);
    const fontSize = parseFloat(cs.fontSize) || 13;
    const lineH = parseFloat(cs.lineHeight) || Math.round(fontSize * 1.3);
    labelType = {
      fontSize,
      font: `${cs.fontWeight} ${fontSize}px ${cs.fontFamily}`,
      lineH,
      textMax: Math.round(fontSize * LABEL_TEXT_EM),
      chromeX: (parseFloat(cs.paddingLeft) || 0) + (parseFloat(cs.paddingRight) || 0)
        + (parseFloat(cs.borderLeftWidth) || 0) + (parseFloat(cs.borderRightWidth) || 0),
      chromeY: (parseFloat(cs.paddingTop) || 0) + (parseFloat(cs.paddingBottom) || 0)
        + (parseFloat(cs.borderTopWidth) || 0) + (parseFloat(cs.borderBottomWidth) || 0),
      motifX: (parseFloat(ms.width) || 0)
        + (parseFloat(ms.marginLeft) || 0) + (parseFloat(ms.marginRight) || 0),
    };
    probe.remove();
    return labelType;
  }

  /** Type moved under us — remeasure everything that was derived from it. */
  function resetBadgeType() {
    labelType = null;
    measureCache.clear();
  }

  /** Catch the badge's type moving under us across resize/font-size changes. */
  function syncBadgeType() {
    const was = labelType ? labelType.fontSize : 0;
    labelType = null;
    const now = badgeType().fontSize;
    if (was && Math.abs(now - was) < 0.5) return false;
    measureCache.clear();
    return true;
  }

  /** Every shape one name can wear, shallowest first (lib/badgeMeasure.js). */
  function badgeShapes(name) {
    let shapes = measureCache.get(name);
    if (shapes) return shapes;
    if (!measureCtx) measureCtx = document.createElement('canvas').getContext('2d');
    const { font, textMax } = badgeType();
    measureCtx.font = font;
    shapes = measureShapes(measureCtx, name, textMax, LABEL_MAX_LINES);
    measureCache.set(name, shapes);
    return shapes;
  }

  // --- LABEL DRAG GESTURES ---
  function onLabelTouchMove(event) {
    if (!labelGesture) return;
    if (labelGesture.mode === 'pan') {
      const t = touchById(event.touches, labelGesture.id);
      if (!t) return;
      const dx = t.clientX - labelGesture.x;
      const dy = t.clientY - labelGesture.y;
      if (!labelGestureMoved && Math.hypot(dx, dy) < TAP_SLOP) return;
      labelGestureMoved = true;
      labelGesture.x = t.clientX;
      labelGesture.y = t.clientY;
      panQuiltBy(dx, dy);
    } else {
      const a = touchById(event.touches, labelGesture.ids[0]);
      const b = touchById(event.touches, labelGesture.ids[1]);
      if (!a || !b) return;
      const dist = touchDistance(a, b);
      if (labelGesture.dist > 0 && dist > 0) {
        zoomQuiltBy(dist / labelGesture.dist, (a.clientX + b.clientX) / 2, (a.clientY + b.clientY) / 2);
      }
      labelGesture.dist = dist;
    }
  }

  function onLabelMouseMove(event) {
    if (!labelGesture || labelGesture.mode !== 'drag') return;
    if (!(event.buttons & 1)) {
      endLabelGesture();
      return;
    }
    const dx = event.clientX - labelGesture.x;
    const dy = event.clientY - labelGesture.y;
    if (!labelGestureMoved && Math.hypot(dx, dy) < DRAG_SLOP) return;
    labelGestureMoved = true;
    labelGesture.x = event.clientX;
    labelGesture.y = event.clientY;
    hideTooltip(); // a drag isn't a hover
    panQuiltBy(dx, dy);
  }

  function holdLabelForGesture(el) {
    labelHoldovers.add(el);
  }

  function releaseLabelHoldovers() {
    for (const el of labelHoldovers) {
      if (el.classList.contains('gesture-holdover')) el.remove();
    }
    labelHoldovers.clear();
  }

  function detachLabelGestureListeners() {
    labelGesture = null;
    window.removeEventListener('touchmove', onLabelTouchMove);
    window.removeEventListener('touchend', endLabelGesture);
    window.removeEventListener('touchcancel', endLabelGesture);
    window.removeEventListener('mousemove', onLabelMouseMove);
    window.removeEventListener('mouseup', endLabelGesture);
  }

  function endLabelGesture() {
    detachLabelGestureListeners();
    releaseLabelHoldovers();
  }

  function attachLabelGestures(el) {
    if (getScrollPan()) return;
    el.addEventListener('touchstart', (event) => {
      detachLabelGestureListeners();
      const touches = event.touches;
      if (touches.length === 1) {
        labelGesture = {
          mode: 'pan',
          id: touches[0].identifier,
          x: touches[0].clientX,
          y: touches[0].clientY,
        };
        labelGestureMoved = false;
      } else if (touches.length === 2) {
        labelGesture = {
          mode: 'pinch',
          ids: [touches[0].identifier, touches[1].identifier],
          dist: touchDistance(touches[0], touches[1]),
        };
        labelGestureMoved = true; // a pinch is never a tap
      } else {
        return;
      }
      holdLabelForGesture(el);
      window.addEventListener('touchmove', onLabelTouchMove, { passive: true });
      window.addEventListener('touchend', endLabelGesture, { passive: true });
      window.addEventListener('touchcancel', endLabelGesture, { passive: true });
    }, { passive: true });

    el.addEventListener('mousedown', (event) => {
      if (event.button !== 0) return; // left button only, as d3's zoom does
      endLabelGesture();
      labelGesture = { mode: 'drag', x: event.clientX, y: event.clientY };
      labelGestureMoved = false;
      event.preventDefault();
      window.addEventListener('mousemove', onLabelMouseMove);
      window.addEventListener('mouseup', endLabelGesture);
    });
  }

  /** Wear one of the name's shapes in place without rebuilding the badge. */
  function applyBadgeShape(label, textW, lines) {
    if (label.__textW === textW && label.__lines === lines) return;
    const nameSpan = label.__name;
    nameSpan.style.webkitLineClamp = String(lines);
    nameSpan.style.width = lines > 1 ? textW + 'px' : '';
    nameSpan.style.maxWidth = lines > 1 ? '' : badgeType().textMax + 'px';
    label.__textW = textW;
    label.__lines = lines;
  }

  /** Build one badge carrying the patch's motif, name, and hover/click/drag bindings. */
  function createLabelElement(tile, textW, lines, role, motif) {
    const label = document.createElement('div');
    label.className = 'patch-label lt-vellum';

    const motifSvg = createMotifElement(tile.data, 12, 'currentColor');
    motifSvg.classList.add('label-motif');
    motifSvg.setAttribute('aria-hidden', 'true');
    label.appendChild(motifSvg);

    const nameSpan = document.createElement('span');
    nameSpan.className = 'label-name';
    nameSpan.textContent = tile.data.name || '';
    label.appendChild(nameSpan);
    label.__name = nameSpan;
    if (tile.data.is_unclaimed) {
      label.classList.add('unclaimed');
      const said = document.createElement('span');
      said.className = 'lt-sr-only';
      said.textContent = ' (Unclaimed)';
      label.appendChild(said);
    }
    applyBadgeShape(label, textW, lines);

    const tileData = tile.data;
    label.addEventListener('pointerenter', (event) => {
      if (!isHoverPointer(event)) return;
      engageDim(tileData.id);
      onPatchHover(tileData);
      if (!tipHeld(event)) showTooltip(tileData, event.clientX, event.clientY);
    });
    label.addEventListener('pointermove', (event) => {
      if (!isHoverPointer(event)) return;
      moveTooltip(event.clientX, event.clientY);
    });
    label.addEventListener('pointerleave', () => {
      releaseDim();
      onPatchHover(null);
      hideTooltip();
    });
    label.addEventListener('click', (event) => {
      holdTooltip(event);
      if (labelGestureMoved) {
        labelGestureMoved = false;
        return;
      }
      if (tileData.slug) onPatchClick(tileData.slug, tileData._source || null);
    });
    attachLabelGestures(label);
    label.addEventListener('wheel', (event) => {
      const svg = getContainerEl()?.querySelector('svg');
      if (svg) svg.dispatchEvent(new WheelEvent(event.type, event));
    }, { passive: true });

    label.__data = tile.data;
    label.__role = role;
    label.__motif = motif;
    return label;
  }

  function dropLabelElement(el) {
    if (labelHoldovers.has(el)) el.classList.add('gesture-holdover');
    else el.remove();
  }

  function dropAllLabels() {
    for (const el of labelEls.values()) dropLabelElement(el);
    labelEls.clear();
  }

  function updateLabels() {
    const labelsEl = getLabelsEl();
    if (!labelsEl) return;
    const showLabels = getShowLabels();
    if (!showLabels) {
      dropAllLabels();
      const before = labeledPatchIds;
      labeledPatchIds = new Set();
      syncMotifMarks(before);
      return;
    }
    if (QX.names) { updateCaptions(); return; }

    const t = getTransform();
    const k = t.k;
    const { vw, vh } = getFrameSize();
    const { x: canvasOffsetX, y: canvasOffsetY } = getCanvasOffset();
    const placedTiles = getPlacedTiles();
    const tileMap = getTileMap();
    const selectedPatchSlug = getSelectedSlug();

    const heldBadge = labeledPatchIds;
    labeledPatchIds = new Set();

    // Incumbents first, then by size descending so larger labels get priority
    // in collision detection.
    const sortedTiles = [...placedTiles].sort((a, b) =>
      (heldBadge.has(b.data.id) ? 1 : 0) - (heldBadge.has(a.data.id) ? 1 : 0)
      || b.pxSize - a.pxSize);

    const labelRects = [];

    // The open square's words are its label, drawn in the quilt rather than
    // in this layer, so a neighbour's badge spilling over it would cover the
    // only thing it says. It goes in first, as a label nobody can displace.
    for (const [, item] of tileMap) {
      if (!item.tile.isOpen || !item.visible) continue;
      const o = item.tile;
      labelRects.push({
        x: t.x + (canvasOffsetX + o.px) * k,
        y: t.y + (canvasOffsetY + o.py) * k,
        w: o.pxSize * k,
        h: o.pxSize * k,
      });
    }

    for (const tile of sortedTiles) {
      const tilePx = tile.pxSize;
      const screenPx = tilePx * k;
      const held = heldBadge.has(tile.data.id);
      if (screenPx < (held ? LABEL_KEEP_PX : LABEL_MIN_PX)) continue;

      const worldX = canvasOffsetX + tile.px + tilePx / 2;
      const worldY = canvasOffsetY + tile.py + tilePx / 2;
      const screenX = t.x + worldX * t.k;
      const screenY = t.y + worldY * t.k;

      if (screenX < -150 || screenX > vw + 150 ||
          screenY < -50 || screenY > vh + 50) continue;

      const name = tile.data.name || '';
      const role = getRole(tile.data.slug);
      const motif = motifKeyForPatch(tile.data);
      const { chromeX: pillX, chromeY, lineH, motifX } = badgeType();
      const chromeX = pillX + motifX;

      const relax = held
        ? Math.max(0, Math.min(1, (screenPx - LABEL_MIN_PX) / (LABEL_ROOMY_PX - LABEL_MIN_PX)))
        : 0;
      const gap = LABEL_GAP + (LABEL_KEEP_GAP - LABEL_GAP) * relax;

      let shape = null;
      let rect = null;
      for (const candidate of badgeShapes(name)) {
        const labelW = candidate.textW + chromeX;
        const labelH = chromeY + candidate.lines * lineH;
        const box = {
          x: screenX - labelW / 2,
          y: screenY - labelH / 2,
          w: labelW,
          h: labelH,
        };

        let collides = false;
        for (const existing of labelRects) {
          if (box.x - gap < existing.x + existing.w &&
              box.x + box.w + gap > existing.x &&
              box.y - gap < existing.y + existing.h &&
              box.y + box.h + gap > existing.y) {
            collides = true;
            break;
          }
        }
        if (collides) continue;
        shape = candidate;
        rect = box;
        break;
      }

      if (!shape) continue;
      const { textW, lines } = shape;

      labelRects.push(rect);
      labeledPatchIds.add(tile.data.id);

      const id = tile.data.id;
      let label = labelEls.get(id);
      if (label && (label.__data !== tile.data || label.__role !== role || label.__motif !== motif)) {
        dropLabelElement(label);
        labelEls.delete(id);
        label = null;
      }
      if (!label) {
        label = createLabelElement(tile, textW, lines, role, motif);
        labelEls.set(id, label);
      }
      if (label.parentNode !== labelsEl) labelsEl.appendChild(label);

      applyBadgeShape(label, textW, lines);
      label.classList.toggle('selected', tile.data.slug === selectedPatchSlug);
      label.style.translate = `${screenX}px ${screenY}px`;
    }

    for (const [id, el] of labelEls) {
      if (labeledPatchIds.has(id)) continue;
      labelEls.delete(id);
      dropLabelElement(el);
    }

    syncMotifMarks(heldBadge);
  }

  /**
   * Experiment: a name inside its own tile. A caption sits along the bottom
   * edge of every tile big enough to hold one and is never wider than the
   * tile, so two captions cannot collide and none has to lose its place.
   */
  function updateCaptions() {
    const labelsEl = getLabelsEl();
    const before = labeledPatchIds;
    if (labelEls.size) dropAllLabels();
    labeledPatchIds = new Set();
    if (before.size) syncMotifMarks(before);

    const t = getTransform();
    const k = t.k;
    const { vw, vh } = getFrameSize();
    const { x: canvasOffsetX, y: canvasOffsetY } = getCanvasOffset();
    const placedTiles = getPlacedTiles();
    const live = new Set();
    for (const tile of placedTiles) {
      const side = tile.pxSize * k;
      if (side < 44) continue;
      const x = t.x + (canvasOffsetX + tile.px) * k;
      const y = t.y + (canvasOffsetY + tile.py) * k;
      if (x > vw || y > vh || x + side < 0 || y + side < 0) continue;
      const id = tile.data.id;
      let el = qxCaptions.get(id);
      if (!el) {
        el = document.createElement('div');
        el.textContent = tile.data.name || '';
        el.style.cssText = 'position:absolute;left:0;top:0;box-sizing:border-box;'
          + 'pointer-events:none;overflow:hidden;font-weight:600;line-height:1.15;'
          + 'padding:2px 5px;border-radius:3px;color:var(--color-text);'
          + 'background:color-mix(in srgb, var(--color-surface) 88%, transparent);'
          + 'display:-webkit-box;-webkit-box-orient:vertical;overflow-wrap:anywhere;';
        qxCaptions.set(id, el);
      }
      if (el.parentNode !== labelsEl) labelsEl.appendChild(el);
      el.style.maxWidth = `${Math.round(Math.min(x + side, vw) - Math.max(x, 0) - 8)}px`;
      el.style.fontSize = side < 72 ? '10px' : side < 130 ? '11.5px' : '13px';
      el.style.webkitLineClamp = side < 60 ? '1' : side < 110 ? '2' : '3';
      const ax = Math.max(x, 0) + 4;
      const ay = Math.min(y + side, vh) - 4;
      el.style.transform = `translate(${ax.toFixed(1)}px, ${ay.toFixed(1)}px) translateY(-100%)`;
      live.add(id);
    }
    for (const [id, el] of qxCaptions) {
      if (live.has(id)) continue;
      el.remove();
      qxCaptions.delete(id);
    }
  }

  function hasLabel(id) {
    return labelEls.has(id);
  }

  function destroy() {
    endLabelGesture();
    labelEls.clear();
    qxCaptions.clear();
  }

  return {
    badgeType,
    resetBadgeType,
    syncBadgeType,
    badgeShapes,
    dropAllLabels,
    updateLabels,
    hasLabel,
    endLabelGesture,
    destroy,
  };
}
