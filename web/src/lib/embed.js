/**
 * The snippet a patch pastes into its own website to show its upcoming
 * public events (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md).
 *
 * It is one iframe and nothing else. `sandbox` without allow-scripts or
 * allow-same-origin means the host's browser will not run a script in the
 * frame or give it a cookie even if this site were changed to try;
 * `referrerpolicy` keeps the host page's address from being sent here.
 */

/** Rough height of the framed page: each row under its own day heading, then the footer line. */
export const EMBED_ROW_HEIGHT = 110;
export const EMBED_ROWS = 5;

/** The framed page's address. `accent` is a color as `#rrggbb`. */
export function embedUrl(origin, slug, { theme = '', accent = '' } = {}) {
  const params = new URLSearchParams();
  if (theme === 'light' || theme === 'dark') params.set('theme', theme);
  const hex = /^#?([0-9a-f]{6})$/i.exec(accent || '');
  if (hex) params.set('accent', hex[1].toLowerCase());
  const query = params.toString();
  return `${origin}/embed/patches/${encodeURIComponent(slug)}/events${query ? `?${query}` : ''}`;
}

const escapeAttr = (s) => String(s)
  .replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

/** The markup to paste. */
export function embedSnippet(origin, slug, patchName, options = {}) {
  const height = EMBED_ROWS * EMBED_ROW_HEIGHT + 50;
  return `<iframe src="${escapeAttr(embedUrl(origin, slug, options))}"`
    + ` title="${escapeAttr(`Upcoming events from ${patchName || slug}`)}"`
    + ' loading="lazy" referrerpolicy="no-referrer"'
    + ' sandbox="allow-popups allow-popups-to-escape-sandbox"'
    + ` style="width:100%;max-width:40rem;height:${height}px;border:0"></iframe>`;
}
