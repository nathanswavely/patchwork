import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { quiltLayout, quiltOrder, OPEN_SQUARE_ID } from '../lib/quiltLayout.js';
import { composeGroupLayouts } from '../lib/quiltRegions.js';
import { showsOpenSquare, OPEN_SQUARE_BELOW, OPEN_SQUARE_HREF } from '../lib/openSquare.js';
import { quiltCanvasSource } from './quiltCanvasSource.js';

// The open square (docs/adr/2026-12-04-a-signed-in-person-starts-on-their-own-quilt.md).

function makePatches(n, members = () => 0) {
  return Array.from({ length: n }, (_, i) => ({
    id: `patch-${i}`,
    name: `Patch ${i}`,
    member_count: members(i),
    event_count: 0,
  }));
}

function cellsOf(t) {
  const out = [];
  for (let r = 0; r < t.currentSize; r++) {
    for (let c = 0; c < t.currentSize; c++) out.push(`${t.gridPos.col + c},${t.gridPos.row + r}`);
  }
  return out;
}

describe('when My Quilt shows the open square', () => {
  it('shows below the threshold, in My Quilt only, and never on an empty quilt', () => {
    expect(OPEN_SQUARE_BELOW).toBe(5);
    expect(showsOpenSquare('my', 0)).toBe(false);
    expect(showsOpenSquare('my', 1)).toBe(true);
    expect(showsOpenSquare('my', OPEN_SQUARE_BELOW - 1)).toBe(true);
    expect(showsOpenSquare('my', OPEN_SQUARE_BELOW)).toBe(false);
    expect(showsOpenSquare('local', 1)).toBe(false);
  });

  it('leads to discovery mode', () => {
    expect(OPEN_SQUARE_HREF).toBe('/discover');
  });
});

describe('placing the open square', () => {
  it('is absent unless asked for', () => {
    const { tiles } = quiltLayout(makePatches(3), []);
    expect(tiles.some(t => t.isOpen)).toBe(false);
  });

  it('lays one square, touching the quilt, overlapping nothing', () => {
    for (let n = 1; n < OPEN_SQUARE_BELOW; n++) {
      const { tiles } = quiltLayout(makePatches(n, i => i * 3), [], undefined, { openSquare: true });
      const open = tiles.filter(t => t.isOpen);
      expect(open).toHaveLength(1);
      expect(open[0].id).toBe(OPEN_SQUARE_ID);
      expect(open[0].isFiller).toBe(true);

      const taken = new Set();
      for (const t of tiles.filter(t => !t.isOpen)) cellsOf(t).forEach(c => taken.add(c));
      for (const c of cellsOf(open[0])) expect(taken.has(c)).toBe(false);

      const touches = cellsOf(open[0]).some(c => {
        const [x, y] = c.split(',').map(Number);
        return [[1, 0], [-1, 0], [0, 1], [0, -1]].some(([dx, dy]) => taken.has(`${x + dx},${y + dy}`));
      });
      expect(touches).toBe(true);
    }
  });

  it('never moves a patch', () => {
    const patches = makePatches(4, i => i * 4);
    const without = quiltLayout(patches, []).tiles.filter(t => !t.isFiller);
    const withSq = quiltLayout(patches, [], undefined, { openSquare: true }).tiles.filter(t => !t.isFiller);
    expect(withSq.map(t => [t.id, t.gridPos, t.currentSize]))
      .toEqual(without.map(t => [t.id, t.gridPos, t.currentSize]));
  });

  it('is no bigger than 2 and no bigger than the smallest patch', () => {
    const one = quiltLayout(makePatches(1, () => 40), [], undefined, { openSquare: true }).tiles;
    const open = one.find(t => t.isOpen);
    const patch = one.find(t => !t.isFiller);
    expect(open.currentSize).toBeLessThanOrEqual(2);
    expect(open.currentSize).toBeLessThanOrEqual(patch.currentSize);
  });

  it('is not a patch to anything that orders patches', () => {
    const patches = makePatches(3);
    expect(quiltOrder(patches, [])).not.toContain(OPEN_SQUARE_ID);
  });

  it('belongs to the home region only', () => {
    const groups = [
      { key: 'home', home: true, children: makePatches(2) },
      { key: 'remote', home: false, children: makePatches(2).map(p => ({ ...p, id: `r-${p.id}` })) },
    ];
    const layout = composeGroupLayouts(groups, new Map(), null, { openSquare: true });
    const open = layout.tiles.filter(t => t.isOpen);
    expect(open).toHaveLength(1);
    expect(open[0]._groupKey).toBe('home');
    const home = layout.groups.find(g => g.key === 'home');
    expect(open[0].gridPos.col + open[0].currentSize).toBeLessThanOrEqual(home.maxCol);
  });
});

// Source-text checks: there is no render library here, so these hold the
// canvas to the rules the layout cannot state on its own.
describe('the canvas and the open square', () => {
  const canvas = quiltCanvasSource();

  it('takes no seam', () => {
    expect(canvas).toMatch(/layout\.tiles\.filter\(t => !t\.isOpen\)/);
  });

  it('only lays the square over the whole quilt, not a narrowed one', () => {
    expect(canvas).toMatch(/openSquare: showAll && wantsOpenSquare\(\)/);
  });

  it('is reachable from the keyboard', () => {
    expect(canvas).toMatch(/\.attr\('tabindex', 0\)/);
    expect(canvas).toMatch(/event\.key === 'Enter'/);
  });
});
