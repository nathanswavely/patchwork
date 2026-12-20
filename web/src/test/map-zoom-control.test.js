import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

// One pair of zoom buttons for both canvases, beside the Quilt/Map switch at
// the canvas's bottom-right. The map used to wear Leaflet's own control in a
// corner of its own (moved once already, from under the nav rail, where no
// click reached it), and the quilt had none. The frontend suite reads source
// text, so this pins the wiring, not the pixels; the pixels were measured in
// the browser.
describe('canvas zoom controls', () => {
  const map = () => source('components/MapView.svelte');
  const quilt = () => source('components/QuiltCanvas.svelte');
  const shell = () => shellSource();
  const store = () => source('stores/canvasZoom.svelte.js');

  it('stand beside the Quilt/Map switch, with or without a map', () => {
    expect(shell()).toMatch(/\.canvas-controls \{[^}]*right: calc\(var\(--pw-cards-pane-w/);
    expect(shell()).toMatch(/\.canvas-controls \{[^}]*bottom: 36px/);
    // The switch only exists where the map does; the zoom is always there.
    expect(shell()).toMatch(/<div class="canvas-controls" class:dock-open=\{dockOpen\}>\s*\{#if mapEnabled\}\s*<div class="canvas-view"/);
    expect(shell()).toMatch(/\{#if hasCanvasZoom\(\)\}\s*<div class="canvas-zoom"/);
    expect(shell()).toContain('aria-label="Zoom in"');
    expect(shell()).toContain('aria-label="Zoom out"');
  });

  it('stop at the canvas’s limits', () => {
    expect(shell()).toContain('disabled={!canZoomIn()}');
    expect(shell()).toContain('disabled={!canZoomOut()}');
    expect(quilt()).toMatch(/reportCanvasZoom\(event\.transform\.k < ZOOM_MAX/);
    expect(map()).toMatch(/instance\.getZoom\(\) < instance\.getMaxZoom\(\)/);
  });

  it('drive whichever canvas is showing', () => {
    expect(quilt()).toMatch(/if \(!interactive\) return;\s*return attachCanvasZoom\(stepZoom\);/);
    expect(map()).toContain('attachCanvasZoom(');
    // Switching surfaces mounts the next canvas before the last one's
    // cleanup runs, so a detach must not clear its successor.
    expect(store()).toMatch(/if \(driver === d\)/);
  });

  it('zoom about the middle the reader can see, not behind the cards pane', () => {
    expect(quilt()).toMatch(/function stepZoom[\s\S]{0,400}vw \* insetRight/);
    expect(map()).toMatch(/setZoomAround\(middle/);
  });

  it('replace Leaflet’s own control, on every width', () => {
    expect(map()).toMatch(/zoomControl:\s*false/);
    expect(map()).not.toContain('L.control.zoom');
    expect(map()).not.toContain('.leaflet-control-zoom');
  });

  it('stand on their side above the filter button on a phone', () => {
    // The view choice rides the floating pill there, so only the zoom stays,
    // in the filter button's width, one 44px step (36px and its gap) above
    // it. The filter sheet sits on a higher layer and opens over it.
    expect(shell()).toMatch(/\.canvas-controls \{\s*right: 12px;\s*bottom: calc\(var\(--pw-canvas-chrome-bottom\) \+ 44px\);/);
    expect(shell()).toMatch(/\.canvas-zoom \{\s*flex-direction: column-reverse;\s*width: 36px;/);
    expect(shell()).toMatch(/\.canvas-controls\.dock-open,\s*\.canvas-view \{\s*display: none;/);
    const sheetZ = Number(shell().match(/\.filter-sheet \{[^}]*z-index: (\d+)/)?.[1]);
    const controlsZ = Number(shell().match(/\.canvas-controls \{[^}]*z-index: (\d+)/)?.[1]);
    expect(sheetZ).toBeGreaterThan(controlsZ);
    // The List view covers the canvas without unmounting it.
    expect(source('pages/SocialHome.svelte')).toContain("hideCanvasZoom(winW <= 768 && mobileView === 'list')");
  });

  it('keeps the top corner under the glass bar', () => {
    expect(map()).toMatch(/\.leaflet-top\)\s*\{\s*top:\s*64px/);
  });
});

// The shell's markup and rules now live in SocialShell and the children it
// was split into; assertions about "the shell" read all of them.
function shellSource() {
  return [
    'components/SocialShell.svelte',
    'components/QuiltScopeSwitcher.svelte',
    'components/CanvasControls.svelte',
    'components/ShellRail.svelte',
    'components/ShellSheets.svelte',
  ].map((p) => source(p)).join('\n');
}
