// QuiltCanvas.svelte was split into cohesive modules under lib/quilt/. Tests
// that assert on the canvas's source read all of its parts, so an assertion
// still finds its text wherever it now lives.
import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const srcDir = resolve(dirname(fileURLToPath(import.meta.url)), '..');

export const quiltCanvasParts = [
  'components/QuiltCanvas.svelte',
  'lib/quilt/camera.js',
  'lib/quilt/cloth.js',
  'lib/quilt/cornerMarks.js',
  'lib/quilt/draw.js',
  'lib/quilt/hoverDim.js',
  'lib/quilt/labels.js',
  'lib/quilt/runtime.js',
  'lib/quilt/scene.js',
  'lib/quilt/tooltip.js',
];

export function quiltCanvasSource() {
  return quiltCanvasParts.map((p) => readFileSync(resolve(srcDir, p), 'utf8')).join('\n');
}

export function quiltCanvasFiles() {
  return quiltCanvasParts.map((p) => readFileSync(resolve(srcDir, p), 'utf8'));
}
