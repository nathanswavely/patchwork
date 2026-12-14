import { describe, it, expect, vi, afterEach } from 'vitest';
import {
  GAP_PX, GAP_GROW_FROM_PX, GAP_FADE_MS, gapGrowth, gapInsets, gapTier, recutWithFade,
} from '../lib/quiltGap.js';

// docs/adr/2026-12-14-the-gap-grows-as-you-zoom-in.md

/** The gap two neighbours leave between them, on screen, at scale k. */
function screenGap(k, bu) {
  const inset = gapInsets([{ col: 0, row: 0, size: 1, id: 'a' }], [], k, bu).get('0,0');
  return (inset.r + inset.l) * k;
}

describe('the gap grows as you zoom in', () => {
  it('keeps GAP_PX while a cell is no wider than GAP_GROW_FROM_PX on screen', () => {
    expect(gapGrowth(1, 80)).toBe(1);
    expect(gapGrowth(0.5, 80)).toBe(1);
    // A phone opens at about twice the zoom over a cell of about 30 units.
    expect(gapGrowth(2, 30)).toBe(1);
    expect(screenGap(1, 80)).toBeCloseTo(GAP_PX, 5);
  });

  it('grows as the square root of the cell past that', () => {
    expect(gapGrowth(2, GAP_GROW_FROM_PX)).toBeCloseTo(Math.SQRT2, 5);
    expect(gapGrowth(4, GAP_GROW_FROM_PX)).toBeCloseTo(2, 5);
    // The prototype's readout at its 90-unit cell: 7.1 px at 2x, 10 px at 4x.
    expect(screenGap(2, 90)).toBeCloseTo(7.07, 2);
    expect(screenGap(4, 90)).toBeCloseTo(10, 5);
  });

  it('never narrows the gap as the zoom goes in', () => {
    let last = 0;
    for (let t = -2; t <= 3; t++) {
      const k = Math.pow(2, t);
      const g = screenGap(k, 80);
      expect(g).toBeGreaterThanOrEqual(last);
      last = g;
    }
  });

  it('is still cut per tier, so a zoom inside one is a transform', () => {
    expect(gapTier(1.3)).toBe(1);
    const a = gapInsets([{ col: 0, row: 0, size: 1, id: 'a' }], [], 1.3, 80).get('0,0');
    const b = gapInsets([{ col: 0, row: 0, size: 1, id: 'a' }], [], 0.8, 80).get('0,0');
    expect(a).toEqual(b);
  });

  it('without a cell size, cuts the held gap as before', () => {
    expect(screenGap(4, 0)).toBeCloseTo(GAP_PX, 5);
  });
});

describe('a re-cut fades in', () => {
  afterEach(() => { vi.useRealTimers(); document.body.innerHTML = ''; });

  function quilt() {
    document.body.innerHTML =
      '<svg><g id="zoom"><g id="content"><rect id="r" class="tile"></rect></g><g id="marks"></g></g></svg>';
    return document.getElementById('content');
  }

  it('lays an inert copy over the re-cut quilt and takes it away', () => {
    vi.useFakeTimers();
    const node = quilt();
    let ghostDuringRecut = null;
    recutWithFade(node, () => { ghostDuringRecut = node.nextSibling; });
    // The copy is in place before the re-cut, so no frame shows the jump.
    expect(ghostDuringRecut?.getAttribute('class')).toBe('quilt-recut-ghost');
    const ghost = document.querySelector('.quilt-recut-ghost');
    expect(ghost.querySelectorAll('[id]').length).toBe(0);
    expect(ghost.getAttribute('aria-hidden')).toBe('true');
    expect(ghost.style.pointerEvents).toBe('none');
    expect(ghost.style.opacity).toBe('0');
    // Under everything that was above the quilt.
    expect(ghost.nextSibling.id).toBe('marks');
    vi.advanceTimersByTime(GAP_FADE_MS + 60);
    expect(document.querySelector('.quilt-recut-ghost')).toBeNull();
  });

  it('takes an unfinished copy away before laying the next', () => {
    const node = quilt();
    recutWithFade(node, () => {});
    recutWithFade(node, () => {});
    expect(document.querySelectorAll('.quilt-recut-ghost').length).toBe(1);
  });

  it('just re-cuts with reduced motion', () => {
    const node = quilt();
    const mm = window.matchMedia;
    window.matchMedia = () => ({ matches: true });
    try {
      let ran = false;
      recutWithFade(node, () => { ran = true; });
      expect(ran).toBe(true);
      expect(document.querySelector('.quilt-recut-ghost')).toBeNull();
    } finally {
      window.matchMedia = mm;
    }
  });
});
