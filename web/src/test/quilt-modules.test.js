import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import {
  filterVisibleIds,
  computeVisibleTilesBounds,
  computeFitView,
  computeFitTransform,
  computeCenterOffset,
  computeInViewIds,
  computePaneShiftDx,
} from '../lib/quilt/camera.js';
import { createHoverDim, DIM_DWELL_MS, DIM_RELEASE_MS } from '../lib/quilt/hoverDim.js';
import { formatTooltipHtml } from '../lib/quilt/tooltip.js';

describe('quilt/camera', () => {
  const patches = [
    { id: 'p1', name: 'Printmaking Guild', description: 'Linocuts and woodblocks', tags: ['printmaking', 'art'] },
    { id: 'p2', name: 'Bike Co-op', description: 'Community bicycle repair', tags: ['bikes'] },
    { id: 'p3', name: 'Community Garden', description: 'Raised beds and seeds', tags: ['garden', 'art'] },
  ];

  it('filters visible IDs by tags and search query', () => {
    expect(filterVisibleIds(null, [], '')).toEqual(new Set());
    expect(filterVisibleIds(patches, [], '')).toEqual(new Set(['p1', 'p2', 'p3']));
    expect(filterVisibleIds(patches, ['art'], '')).toEqual(new Set(['p1', 'p3']));
    expect(filterVisibleIds(patches, [], 'bicycle')).toEqual(new Set(['p2']));
    expect(filterVisibleIds(patches, ['art'], 'garden')).toEqual(new Set(['p3']));
  });

  it('computes visible tile bounds including open squares and skipping fillers', () => {
    const tiles = [
      { px: 0, py: 0, pxSize: 100, isFiller: false },
      { px: 100, py: 50, pxSize: 50, isFiller: true, isOpen: true },
      { px: 500, py: 500, pxSize: 50, isFiller: true, isOpen: false },
    ];
    expect(computeVisibleTilesBounds(tiles)).toEqual({ minX: 0, minY: 0, maxX: 150, maxY: 100 });
    expect(computeVisibleTilesBounds([tiles[2]])).toBeNull();

    const entries = [
      { tile: tiles[0], visible: true },
      { tile: tiles[1], visible: false },
    ];
    expect(computeVisibleTilesBounds(entries, { checkVisible: true })).toEqual({
      minX: 0, minY: 0, maxX: 100, maxY: 100,
    });
  });

  it('computes fit view and centering transform inside the non-overlaid viewport', () => {
    const bounds = { minX: 0, minY: 0, maxX: 400, maxY: 300 };
    const fit = computeFitView({
      bounds,
      vw: 1200,
      vh: 800,
      insetRight: 0.45,
      insetTop: 48,
      baseUnit: 50,
    });
    expect(fit).not.toBeNull();
    expect(fit.fitPadRight).toBe(540);
    expect(fit.k).toBeGreaterThan(0);

    const tf = computeFitTransform({ fit, offsetX: 100, offsetY: 200, vw: 1200, vh: 800, insetTop: 48 });
    const centerScreenX = tf.tx + (100 + 200) * tf.k;
    const centerScreenY = tf.ty + (200 + 150) * tf.k;
    expect(centerScreenX).toBeCloseTo((1200 + fit.fitPadLeft - fit.fitPadRight) / 2, 5);
    expect(centerScreenY).toBeCloseTo((800 + 48) / 2, 5);
  });

  it('computes center offset and pane-width horizontal shift', () => {
    const layout = { minCol: 1, maxCol: 5, minRow: 2, maxRow: 6 };
    const c = computeCenterOffset(layout, 50, 1000, 800, 0.4);
    expect(c.totalW).toBe(200);
    expect(c.totalH).toBe(200);
    expect(c.oX).toBe(200);
    expect(c.oY).toBe(300);

    expect(computePaneShiftDx(1000, 0.45, 0)).toBe(225);
    expect(computePaneShiftDx(1000, 0, 0.45)).toBe(-225);
    expect(computePaneShiftDx(0, 0.45, 0)).toBe(0);
  });

  it('computes in-view patch IDs stopping at the cards pane insetRight edge', () => {
    const placedTiles = [
      { data: { id: 'left' }, px: 0, py: 0, pxSize: 100 },
      { data: { id: 'behind-pane' }, px: 700, py: 0, pxSize: 100 },
      { data: { id: 'off-top' }, px: 0, py: -200, pxSize: 100 },
    ];
    const ids = computeInViewIds({
      placedTiles,
      transform: { x: 0, y: 0, k: 1 },
      offsetX: 0,
      offsetY: 0,
      vw: 1000,
      vh: 800,
      insetRight: 0.45,
    });
    expect(ids).toEqual(['left']);
  });
});

describe('quilt/hoverDim', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('engages after dwell, switches immediately across tiles, and clears after release delay', () => {
    const allFills = [];
    const tileFills = new Map();
    const makeOverlay = (id) => ({
      attr: (k, v) => { if (k === 'fill') tileFills.set(id, v); },
    });
    const svgSelection = {
      selectAll: () => ({
        attr: (k, v) => { if (k === 'fill') allFills.push(v); },
      }),
    };
    const cornerMarks = new Map([
      ['a', { inner: { select: () => makeOverlay('a') } }],
      ['b', { inner: { select: () => makeOverlay('b') } }],
    ]);

    const dim = createHoverDim({
      getSvgSelection: () => svgSelection,
      getCornerMarks: () => cornerMarks,
    });

    dim.engageDim('a');
    expect(allFills).toHaveLength(0);
    vi.advanceTimersByTime(DIM_DWELL_MS);
    expect(allFills).toEqual(['var(--color-quilt-dim)']);
    expect(tileFills.get('a')).toBe('transparent');
    expect(dim.litPatchId).toBe('a');

    // Crossing to another tile moves the lit hole immediately with no second dwell.
    dim.engageDim('b');
    expect(tileFills.get('b')).toBe('transparent');
    expect(dim.litPatchId).toBe('b');

    dim.releaseDim();
    expect(dim.litPatchId).toBe('b');
    vi.advanceTimersByTime(DIM_RELEASE_MS);
    expect(dim.litPatchId).toBeNull();
    expect(allFills[allFills.length - 1]).toBe('transparent');
  });
});

describe('quilt/tooltip', () => {
  it('escapes HTML in name, description, and tags and renders role/unclaimed metadata', () => {
    const html = formatTooltipHtml({
      name: '<script>alert(1)</script>',
      description: '<b>bold</b> ' + 'x'.repeat(150),
      tags: ['<tag>'],
      is_unclaimed: true,
      follower_count: 1,
      event_count: 3,
    }, 'follower');

    expect(html).not.toContain('<script>');
    expect(html).toContain('&lt;script&gt;alert(1)&lt;/script&gt;');
    expect(html).toContain('&lt;b&gt;bold&lt;/b&gt;');
    expect(html).toContain('\u2026');
    expect(html).toContain('&lt;tag&gt;');
    expect(html).toContain('<span class="tip-unclaimed">Unclaimed</span>');
    expect(html).toContain('You follow this patch');
    expect(html).toContain('1 follower &middot; 3 events');
  });

  it('renders member counts for claimed patches and plural followers for unclaimed patches', () => {
    const claimed = formatTooltipHtml({
      name: 'Clay Studio',
      description: 'Wheel throwing',
      tags: [],
      is_unclaimed: false,
      member_count: 12,
      event_count: 2,
    }, 'admin');
    expect(claimed).not.toContain('tip-unclaimed');
    expect(claimed).toContain("You're an admin here");
    expect(claimed).toContain('12 members &middot; 2 events');

    const unclaimed = formatTooltipHtml({
      name: 'Open Mic',
      is_unclaimed: true,
      follower_count: 4,
      event_count: 0,
    }, undefined);
    expect(unclaimed).toContain('4 followers &middot; 0 events');
    expect(unclaimed).not.toContain('tip-role');
  });
});
