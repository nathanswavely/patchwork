/**
 * Patch names on the map are plain text, never HTML: Leaflet assigns a string
 * passed to bindTooltip via innerHTML, so MapView must hand it a DOM element
 * populated with textContent instead.
 *
 * Source-text assertions, matching the rest of web/src/test/.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('MapView renders patch names as text in Leaflet tooltips', () => {
  const src = source('components/MapView.svelte');

  it('never passes raw node.name directly to bindTooltip', () => {
    expect(src).not.toMatch(/\.bindTooltip\(\s*node\.name\b/);
  });

  it('populates a DOM element via textContent before binding the tooltip', () => {
    const markerFor = src.match(/function markerFor\([\s\S]*?\n {2}\}/);
    expect(markerFor).not.toBeNull();
    expect(markerFor[0]).toMatch(/document\.createElement\(['"]span['"]\)/);
    expect(markerFor[0]).toMatch(/\.textContent\s*=\s*node\.name/);
    expect(markerFor[0]).toMatch(/marker\.bindTooltip\(\s*tooltipEl\b/);
  });
});
