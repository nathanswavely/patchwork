/**
 * The events page's view as a query string (#507), so "what's on this
 * weekend" and "live music this week" can be linked, bookmarked and
 * reloaded:
 *
 *     /events?when=weekend&tags=live-music
 *     /events/my?from=2026-12-10&to=2026-12-12
 *
 * Scope is not here: it is the path suffix (docs/adr/035, lib/scope.js).
 *
 * A preset travels as its name, never as the dates it meant when the link
 * was copied: `when=today` is today for whoever opens it. A custom range is
 * the one thing that travels as dates, because dates are what it is.
 *
 * `internal/middleware/seo.go` reads the same parameters for a shared
 * link's preview title, so a name added here is added there too.
 */

// The relative presets a link may name. 'any' is the default and is never
// written; 'custom' is spelled as from/to rather than as a `when`.
export const WHEN_PRESETS = ['today', 'tomorrow', 'weekend', 'week', 'nextweek', 'month'];

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;

function validDate(s) {
  if (!DATE_RE.test(s || '')) return false;
  const [y, m, d] = s.split('-').map(Number);
  const dt = new Date(Date.UTC(y, m - 1, d));
  return dt.getUTCFullYear() === y && dt.getUTCMonth() === m - 1 && dt.getUTCDate() === d;
}

/** Whether a query carries any of the events page's parameters. */
export function hasEventsParams(query) {
  return ['when', 'from', 'to', 'tags', 'q'].some((k) => query.has(k));
}

/**
 * Reads a URLSearchParams into the page's state:
 * `{ datePreset, customFrom, customTo, tags, q }`.
 *
 * Anything it cannot read falls back to the default rather than failing,
 * since a link is somebody else's input: an unknown `when` is any date, a
 * `to` with no valid `from` is dropped, and a custom range typed backwards
 * is put the right way round.
 */
export function parseEventsQuery(query) {
  const state = { datePreset: 'any', customFrom: '', customTo: '', tags: [], q: '' };

  const when = query.get('when') || '';
  let from = query.get('from') || '';
  let to = query.get('to') || '';
  if (WHEN_PRESETS.includes(when)) {
    state.datePreset = when;
  } else if (validDate(from)) {
    if (!validDate(to)) to = '';
    if (to && to < from) [from, to] = [to, from];
    state.datePreset = 'custom';
    state.customFrom = from;
    state.customTo = to;
  }

  const seen = new Set();
  for (const raw of (query.get('tags') || '').split(',')) {
    const tag = raw.trim().toLowerCase();
    if (tag && !seen.has(tag)) {
      seen.add(tag);
      state.tags.push(tag);
    }
  }

  state.q = (query.get('q') || '').trim();
  return state;
}

/**
 * The query string for a state, without the leading `?`, or '' for the
 * default view. Order is fixed so the same view is always the same URL.
 */
export function eventsQueryString({ datePreset = 'any', customFrom = '', customTo = '', tags = [], q = '' } = {}) {
  const out = new URLSearchParams();
  if (WHEN_PRESETS.includes(datePreset)) {
    out.set('when', datePreset);
  } else if (datePreset === 'custom' && validDate(customFrom)) {
    out.set('from', customFrom);
    if (validDate(customTo)) out.set('to', customTo);
  }
  if (tags.length > 0) out.set('tags', tags.join(','));
  if (q.trim()) out.set('q', q.trim());
  // URLSearchParams escapes the comma; a tag never contains one (tag names
  // are letters, digits and hyphens), so the list reads plainly.
  return out.toString().replace(/%2C/g, ',');
}
