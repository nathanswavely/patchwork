import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// A signed-in cold load of `/` starts the whole quilt's tree request, then the
// start-on-My-Quilt redirect swaps the scope and starts My Quilt's. Whichever
// answered last used to win, so `/my` drew the whole quilt about half the time
// (docs/adr/2026-12-04-a-signed-in-person-starts-on-their-own-quilt.md). There
// is no render library here, so these hold the two loaders to the guard.

const read = (p) => readFileSync(resolve(__dirname, p), 'utf8');

function body(src, name) {
  const start = src.indexOf(`async function ${name}()`);
  expect(start).toBeGreaterThan(-1);
  return src.slice(start, src.indexOf('\n  }\n', start));
}

describe('a tree load overtaken by a scope change', () => {
  for (const [file, fn] of [
    ['../components/QuiltCanvas.svelte', 'loadData'],
    ['../pages/SocialHome.svelte', 'loadPatches'],
  ]) {
    it(`drops its answer in ${fn}`, () => {
      const src = body(read(file), fn);
      expect(src).toMatch(/const seq = \+\+loadSeq;/);
      expect(src).toMatch(/const scope = quiltScope;/);
      // The scope is read once, before the request, never after an await.
      expect(src).not.toMatch(/await[\s\S]*quiltScope/);
      // Every await is followed by the check.
      const awaits = src.match(/await /g).length;
      const checks = src.match(/if \(seq !== loadSeq\) return;/g).length;
      expect(checks).toBeGreaterThanOrEqual(awaits);
    });
  }
});
