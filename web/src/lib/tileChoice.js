// A patch's tile as it is being chosen: a preset (a curated block in a
// palette) or a block of its own drafted from a bundle (docs/adr/004,
// docs/adr/029). Shared by patch creation and Patch Settings → Appearance,
// which preview and save the same choice.
import { PALETTES, PALETTE_KEYS, darken } from './quiltTheme.js';

/**
 * The colors a bundle draws with. Slot 0 is the identity color; a bundle
 * of one or two fabrics still needs a ground, so it gets a darker cut of
 * the first.
 */
export function bundlePalette(bundle) {
  return {
    primary: bundle[0],
    secondary: bundle[1] || bundle[0],
    bg: bundle[2] || darken(bundle[0], 0.55),
    slots: [...bundle],
  };
}

/** A palette key's three colors, in the shape TilePreview draws with. */
export function presetPalette(key) {
  const p = PALETTES[key] || PALETTES[PALETTE_KEYS[0]];
  return { primary: p.primary, secondary: p.secondary, bg: p.bg, slots: [p.primary, p.secondary, p.bg] };
}

/** A palette key as a bundle, which is what a drafted block starts from. */
export function paletteBundle(key) {
  const p = PALETTES[key] || PALETTES[PALETTE_KEYS[0]];
  return [p.primary, p.secondary, p.bg];
}

/**
 * The tile a choice draws. tile: { mode: 'preset' | 'draft', palette,
 * block, draftBlock, bundle, rotation, icon }.
 */
export function tileBlock(tile) {
  return tile.mode === 'draft' ? tile.draftBlock : tile.block;
}

export function tilePalette(tile) {
  return tile.mode === 'draft' && tile.bundle.length ? bundlePalette(tile.bundle) : presetPalette(tile.palette);
}

/**
 * What the choice saves as `appearance`. Only the mode that is selected
 * travels: a block drafted and then left for a preset is not sent.
 */
export function appearanceFor(tile) {
  const a = { rotation: tile.rotation };
  if (tile.mode === 'draft') {
    a.block = JSON.parse(JSON.stringify(tile.draftBlock));
    a.bundle = [...tile.bundle];
  } else {
    a.palette = tile.palette;
    a.block = tile.block;
  }
  if (tile.icon) a.icon = tile.icon;
  return a;
}
