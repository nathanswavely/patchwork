/**
 * A patch's logo (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md).
 *
 * The logo is a layer over the patch, never part of its block: once on the
 * patch page, in its own colours, and once on the tile, printed in a single
 * colour. This file holds what both surfaces and the settings form share:
 * the limits, the resize a file goes through before it is sent, and which
 * colour a print wears.
 */

/** The square a logo is resized to before it leaves the browser. */
export const LOGO_SIDE = 256;

/** What the file picker takes. Never SVG, which can carry script. */
export const LOGO_ACCEPT = ['image/png', 'image/jpeg', 'image/webp'];

/** The print's share of its tile's width, and where its centre sits. */
export const LOGO_TILE_SHARE = 1 / 3;
/** Below this many screen pixels a print is a smudge, so it is not drawn. */
export const LOGO_MIN_PX = 20;
/**
 * Where a tile's name badge sits when the tile wears a print, and where the
 * print sits when the tile wears a badge, as shares of the tile's height.
 * A badge is centred on its tile, which is where the print is, so on a tile
 * with both the print moves up a little and the badge goes under it.
 */
export const LOGO_BADGE_Y = 0.8;
export const LOGO_ABOVE_BADGE_Y = 0.4;

/**
 * Where an image of w by h lands inside the square: scaled to fit whole,
 * centred, never enlarged past its own size unless it is smaller than the
 * square in both directions.
 */
export function fitLogo(w, h, side = LOGO_SIDE) {
  if (!(w > 0) || !(h > 0)) return null;
  const scale = Math.min(side / w, side / h);
  const dw = Math.max(1, Math.round(w * scale));
  const dh = Math.max(1, Math.round(h * scale));
  return { dx: Math.round((side - dw) / 2), dy: Math.round((side - dh) / 2), dw, dh };
}

/**
 * Turn a picked file into the PNG the server takes: drawn whole into a
 * transparent 256 square and encoded here, so the original never leaves the
 * browser. Answers base64 without the data-URL prefix.
 */
export async function fileToLogoPNG(file) {
  if (!LOGO_ACCEPT.includes(file.type)) {
    throw new Error('A logo is a PNG, JPEG or WebP image.');
  }
  const bitmap = await createImageBitmap(file);
  const fit = fitLogo(bitmap.width, bitmap.height);
  if (!fit) throw new Error('That image could not be read.');
  const canvas = document.createElement('canvas');
  canvas.width = LOGO_SIDE;
  canvas.height = LOGO_SIDE;
  const ctx = canvas.getContext('2d');
  ctx.imageSmoothingQuality = 'high';
  ctx.drawImage(bitmap, fit.dx, fit.dy, fit.dw, fit.dh);
  bitmap.close?.();
  const dataURL = canvas.toDataURL('image/png');
  return dataURL.slice(dataURL.indexOf(',') + 1);
}

const HEX6 = /^#[0-9a-f]{6}$/i;

/**
 * The colour a print wears, as six hex digits: white, black, or one of the
 * patch's own fabrics. A slot the bundle no longer has, or a fabric that is
 * not a plain hex colour, prints white.
 */
export function logoPrintHex(print, slots = []) {
  if (print === 'black') return '1b1b1b';
  const slot = /^[0-5]$/.test(print || '') ? slots[Number(print)] : null;
  if (typeof slot === 'string' && HEX6.test(slot)) return slot.slice(1).toLowerCase();
  return 'ffffff';
}

/** The address of a logo's one-colour print in the colour it wears. */
export function logoPrintURL(logo, slots = []) {
  if (!logo?.url) return '';
  return `${logo.url}&print=${logoPrintHex(logo.print, slots)}`;
}

/**
 * Where a print sits on a tile of `size` drawn at zoom `k`, or null where
 * it is not drawn: on a tile too small for it to read.
 */
export function logoPrintBox(size, k, badged) {
  const side = size * LOGO_TILE_SHARE;
  if (side * k < LOGO_MIN_PX) return null;
  const cy = size * (badged ? LOGO_ABOVE_BADGE_Y : 0.5);
  return { x: (size - side) / 2, y: cy - side / 2, side };
}
