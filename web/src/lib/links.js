/**
 * A patch's links, and the short link to the patch itself
 * (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md).
 */

// The server's limits (internal/handler/node_links.go), repeated so the
// editor stops offering what would be refused.
export const MAX_LINKS = 20;
export const MAX_LINK_LABEL = 60;

/**
 * The href a stored address may be given, or '' when it may not be one.
 * The server refuses anything but http(s) on write and drops it on read
 * (internal/handler/node_links.go); this is the same rule held at the
 * href, because a remote quilt's patch and an old cached payload did not
 * pass through that server. An address with no scheme gains https://.
 */
export function httpHref(raw) {
  const s = String(raw ?? '').trim();
  if (!s) return '';
  if (/^https?:\/\//i.test(s)) return s;
  if (/^[a-z][a-z0-9+.-]*:/i.test(s) && !/^[a-z0-9.-]+:[0-9]+(\/|$)/i.test(s)) return '';
  return `https://${s}`;
}

/** The host a link goes to, without www: what a button with no label says. */
export function linkHost(url) {
  try { return new URL(httpHref(url)).hostname.replace(/^www\./, ''); }
  catch { return String(url ?? ''); }
}

/**
 * The link to hand out for a patch. With a short domain it is
 * https://short.example/the-selvage, which the reverse proxy redirects to
 * the patch's page; without one it is the page's own address.
 * `text` is the same link as a person would say or print it.
 */
export function patchShareLink(slug, shortDomain, origin) {
  if (shortDomain) {
    return { url: `https://${shortDomain}/${slug}`, text: `${shortDomain}/${slug}`, short: true };
  }
  const url = `${origin}/patches/${slug}`;
  return { url, text: url.replace(/^https?:\/\//, ''), short: false };
}

/**
 * A QR code for `text` as a grid of booleans, quiet zone not included.
 * The generator is loaded when a code is first asked for: it is no part of
 * reading a page. Nothing leaves the browser.
 */
export async function qrModules(text) {
  const { default: qrcode } = await import('qrcode-generator');
  const qr = qrcode(0, 'M');
  qr.addData(text);
  qr.make();
  const n = qr.getModuleCount();
  const rows = [];
  for (let r = 0; r < n; r++) {
    const row = [];
    for (let c = 0; c < n; c++) row.push(qr.isDark(r, c));
    rows.push(row);
  }
  return rows;
}

/** The quiet zone a QR code needs around it, in modules. */
export const QR_QUIET = 4;

/** One SVG path covering every dark module, offset by the quiet zone. */
export function qrPath(rows) {
  let d = '';
  rows.forEach((row, r) => {
    row.forEach((dark, c) => {
      if (dark) d += `M${c + QR_QUIET} ${r + QR_QUIET}h1v1h-1z`;
    });
  });
  return d;
}

/** Reordering a list by one place; out of range returns the list as it was. */
export function moved(list, index, by) {
  const to = index + by;
  if (index < 0 || index >= list.length || to < 0 || to >= list.length) return list;
  const next = [...list];
  [next[index], next[to]] = [next[to], next[index]];
  return next;
}
