import { describe, it, expect } from 'vitest';
import { readFileSync, writeFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { BLOCKS, blockPieces } from '../lib/quiltBlocks.js';
import { PALETTES, PALETTE_KEYS } from '../lib/quiltTheme.js';

// The server draws a patch's block as a PNG for email, where no script runs
// (internal/handler/tile_png.go). It reads the curated blocks and palettes
// from a file generated here, from the renderers the quilt itself uses, so
// there is one Pinwheel and not two. This test fails when the file is stale:
//   UPDATE_TILE_BLOCKS=1 npx vitest run src/test/the-server-draws-the-same-blocks.test.js

const target = resolve(process.cwd(), '../internal/handler/tile_blocks.json');

function generate() {
  const marker = { primary: 'primary', secondary: 'secondary', bg: 'bg' };
  const round = (n) => Math.round(n * 1e6) / 1e6;
  return {
    blocks: BLOCKS.map((b) => ({
      key: b.key,
      pieces: blockPieces('', marker, { block: b.key }).map(({ pts, fill }) => ({
        slot: fill,
        pts: pts.map(([x, y]) => [round(x), round(y)]),
      })),
    })),
    palettes: PALETTE_KEYS.map((key) => ({
      key,
      primary: PALETTES[key].primary,
      secondary: PALETTES[key].secondary,
      bg: PALETTES[key].bg,
    })),
  };
}

describe('the block data the server draws from', () => {
  it('matches the renderers the quilt uses', () => {
    const fresh = JSON.stringify(generate()) + '\n';
    if (process.env.UPDATE_TILE_BLOCKS) writeFileSync(target, fresh);
    expect(readFileSync(target, 'utf8')).toBe(fresh);
  });

  it('paints every curated piece in one of the three named fabrics', () => {
    for (const b of generate().blocks) {
      expect(b.pieces.length).toBeGreaterThan(0);
      for (const p of b.pieces) expect(['primary', 'secondary', 'bg']).toContain(p.slot);
    }
  });
});
