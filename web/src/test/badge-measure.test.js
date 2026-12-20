/**
 * The badge width rule moved out of QuiltCanvas.svelte into
 * lib/badgeMeasure.js; these hold it with a context whose text is ten
 * pixels a character.
 */
import { describe, it, expect } from 'vitest';
import { measureShapes, balancedWidth } from '../lib/badgeMeasure.js';

const ctx = { measureText: (s) => ({ width: s.length * 10 }) };

describe('badge shapes', () => {
  it('fits a short name on one line', () => {
    expect(measureShapes(ctx, 'Selvage', 200, 3)).toEqual([{ textW: 70, lines: 1 }]);
  });

  it('balances a long name over two lines', () => {
    expect(balancedWidth(ctx, ['Gallery', 'Row', 'Collective'], 2, 0, new Map())).toBe(110);
    const shapes = measureShapes(ctx, 'Gallery Row Collective', 150, 3);
    expect(shapes[0]).toEqual({ textW: 112, lines: 2 });
  });

  it('sits at the cap when nothing fits on word boundaries', () => {
    expect(measureShapes(ctx, 'Supercalifragilistic', 100, 3)).toEqual([{ textW: 100, lines: 2 }]);
  });
});
