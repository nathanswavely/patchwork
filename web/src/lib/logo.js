/**
 * A patch's logo (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md).
 *
 * The logo sits in one square of the patch's drafted block and is drawn
 * wherever the block is. This file holds what the settings form needs: the
 * limits and the resize a file goes through before it is sent. Where the
 * square is, is the block's own data (lib/draftGeometry.js).
 */

/** The square a logo is resized to before it leaves the browser. */
export const LOGO_SIDE = 256;

/** What the file picker takes. Never SVG, which can carry script. */
export const LOGO_ACCEPT = ['image/png', 'image/jpeg', 'image/webp'];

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
