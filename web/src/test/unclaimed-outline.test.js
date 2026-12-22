import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { socialHomeSource } from './socialHomeSource.js';
import { quiltCanvasSource } from './quiltCanvasSource.js';

// How the quilt and the list say a patch is unclaimed (CONTEXT.md "Unclaimed
// outline", GitHub issue 574). The broken chain link in a tile's corner was
// retired: nobody could read it without a hover tooltip, which a phone never
// shows, and on a young quilt it sat on nearly every tile. The quilt's name
// badge is outlined in dashes instead, and a patch card carries the word.
//
// These read source text, as every frontend test here does; what it looks
// like was checked in the running app.
const read = (p) => readFileSync(resolve(__dirname, '..', p), 'utf8');
const quilt = quiltCanvasSource();
const home = socialHomeSource();
const icons = read('lib/patchIcons.js');

describe('an unclaimed patch', () => {
  it('wears no corner glyph anywhere', () => {
    for (const src of [quilt, home, icons]) {
      expect(src).not.toMatch(/LinkBreak/);
      expect(src).not.toMatch(/createUnclaimedMarkGroup/);
    }
    expect(quilt).not.toMatch(/drawCornerMark\(entry, 'unclaimed'/);
  });

  it('has a dashed name badge on the quilt, at the hairline width the badge is measured with', () => {
    expect(quilt).toMatch(/if \(tile\.data\.is_unclaimed\) \{\s*label\.classList\.add\('unclaimed'\)/);
    const rule = quilt.match(/:global\(\.patch-label\.unclaimed\) \{([^}]*)\}/);
    expect(rule).not.toBeNull();
    expect(rule[1]).toMatch(/border-style: dashed/);
    // badgeType() measures the plain badge; a wider border here would make
    // an unclaimed badge a different size from the one collision assumed.
    expect(rule[1]).not.toMatch(/border-width|border:\s/);
  });

  it('says so in words inside the badge, for a reader who cannot see the outline', () => {
    expect(quilt).toMatch(/said\.className = 'lt-sr-only';\s*said\.textContent = ' \(Unclaimed\)';/);
  });

  it('still says Unclaimed in the hover tip', () => {
    expect(quilt).toMatch(/data\.is_unclaimed \? '<span class="tip-unclaimed">Unclaimed<\/span>'/);
  });

  it('carries the word as a chip on its list card, not a glyph and not a dashed card', () => {
    expect(home).toMatch(/\{#if patch\.is_unclaimed\}\s*<span class="card-unclaimed-chip">Unclaimed<\/span>\s*\{\/if\}/);
    // A dashed card border is the open square's.
    expect(home).not.toMatch(/card-title\.unclaimed|patch-card\.unclaimed/);
  });
});
