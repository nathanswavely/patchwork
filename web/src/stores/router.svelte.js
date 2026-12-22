/**
 * Simple client-side router using History API.
 * Supports path parameters like :slug and :id.
 */

import { resetPageMeta } from '../lib/pageMeta.js';

let currentPath = $state(window.location.pathname);
let currentParams = $state({});
let currentQuery = $state(new URLSearchParams(window.location.search));

const routes = [];

export function getPath() {
  return currentPath;
}

export function getParams() {
  return currentParams;
}

export function getQuery() {
  return currentQuery;
}

/**
 * Whether a redirect target (typically from a `?redirect=` query param) is
 * safe to hand to navigate()/replaceRoute(). Only same-origin relative
 * paths are allowed — an absolute URL (`https://evil.example`) or a
 * protocol-relative one (`//evil.example`, or the backslash variant
 * browsers normalize the same way) would send the user off-site, which is
 * exactly what an open-redirect check exists to prevent.
 */
export function isSafeRedirectPath(path) {
  return (
    typeof path === 'string'
    && path.startsWith('/')
    && !path.startsWith('//')
    && !path.startsWith('/\\')
    // The URL parser strips tabs and newlines before it resolves anything,
    // so '/\t/evil.example' arrives as '//evil.example'.
    && !/[\u0000-\u001f\u007f]/.test(path)
  );
}

/**
 * Register a route pattern. Call once at startup.
 *
 * Params are recomputed after every registration: this module initializes
 * before any routes exist, so without this, a direct page load on a deep
 * link (e.g. /patches/x/manage/governance/123) would leave getParams()
 * empty until the first in-SPA navigation.
 */
export function addRoute(pattern, name) {
  const paramNames = [];
  // A trailing '/*' matches one or more remaining segments into `rest`
  // (used for redirect aliases of retired URL schemes — see ADR 003).
  let regexStr = pattern;
  let wildcard = false;
  if (regexStr.endsWith('/*')) {
    wildcard = true;
    regexStr = regexStr.slice(0, -2);
  }
  regexStr = regexStr.replace(/:([^/]+)/g, (_, paramName) => {
    paramNames.push(paramName);
    return '([^/]+)';
  });
  if (wildcard) {
    paramNames.push('rest');
    regexStr += '/(.+)';
  }
  routes.push({
    pattern,
    name,
    regex: new RegExp(`^${regexStr}$`),
    paramNames,
    // 1 for a static segment, 0 for a :param, -1 for the wildcard — used
    // to prefer /events/new over /events/:id regardless of registration
    // order, and any explicit route over a wildcard alias.
    specificity: pattern
      .split('/')
      .map((seg) => (seg === '*' ? -1 : seg.startsWith(':') ? 0 : 1)),
  });
  updateParams();
}

/**
 * Match the current path against registered routes.
 * When several patterns match, the one with static segments in the
 * earliest positions wins (so /events/new beats /events/:id).
 * Returns { name, params } or null.
 */
export function matchRoute() {
  let best = null;
  let bestMatch = null;
  for (const route of routes) {
    const match = currentPath.match(route.regex);
    if (!match) continue;
    if (best && !moreSpecific(route.specificity, best.specificity)) continue;
    best = route;
    bestMatch = match;
  }
  if (!best) return null;
  const params = {};
  best.paramNames.forEach((name, i) => {
    params[name] = decodeURIComponent(bestMatch[i + 1]);
  });
  return { name: best.name, params };
}

// True when a beats b: first position where they differ, static (1) wins.
// Equal specificity keeps the earlier registration (returns false).
function moreSpecific(a, b) {
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    const av = a[i] ?? -1;
    const bv = b[i] ?? -1;
    if (av !== bv) return av > bv;
  }
  return false;
}

/**
 * Navigate to a new path.
 *
 * A new page opens at its top. pushState leaves the window where the last
 * page had it, so without this a page opened from far down a long one
 * arrived scrolled, clamped to its own bottom, with its tab row off screen.
 * The same path (a forced reload of it) keeps its place, and back/forward
 * is handlePopState's, which leaves the browser to restore the position.
 */
// A page holding unsaved work may ask to be consulted before the app
// navigates away from it: the guard is handed the path and answers whether
// to go. One at a time, and the page that set it takes it away.
let leaveGuard = null;

// The title and preview tags belong to the page being left
// (lib/pageMeta.js), except between the pages of one patch, which share
// the patch's name and load it once.
function leavePage(next) {
  const patch = (p) => p.match(/^\/patches\/[^/]+/)?.[0];
  if (patch(next) && patch(next) === patch(currentPath)) return;
  resetPageMeta();
}

/** Set the leave guard; the function returned removes it. */
export function setLeaveGuard(guard) {
  leaveGuard = guard;
  return () => {
    if (leaveGuard === guard) leaveGuard = null;
  };
}

export function navigate(path, options = {}) {
  const [pathname, search] = path.split('?');
  if (pathname === currentPath && !options.force) return;
  if (leaveGuard && pathname !== currentPath && !leaveGuard(path)) return;
  window.history.pushState({}, '', path);
  if (pathname !== currentPath) {
    window.scrollTo(0, 0);
    leavePage(pathname);
  }
  currentPath = pathname;
  currentQuery = new URLSearchParams(search || '');
  updateParams();
}

/**
 * Replace the current history entry.
 */
export function replaceRoute(path) {
  const [pathname, search] = path.split('?');
  window.history.replaceState({}, '', path);
  if (pathname !== currentPath) leavePage(pathname);
  currentPath = pathname;
  currentQuery = new URLSearchParams(search || '');
  updateParams();
}

/**
 * Move the address bar to a patch's current address when the page was
 * opened on one it gave up
 * (docs/adr/2026-12-07-a-patch-can-change-its-address.md). The server
 * answers an old slug for the patch that held it, so a page reached by an
 * in-app link to an old address loads either way; this makes the address
 * it shows the one worth copying. A page load on an old address never gets
 * here: the server redirects it first.
 */
export function followPatchSlug(requested, actual) {
  if (!requested || !actual || requested === actual) return;
  const prefix = `/patches/${requested}`;
  if (currentPath !== prefix && !currentPath.startsWith(`${prefix}/`)) return;
  const query = currentQuery.toString();
  replaceRoute(
    `/patches/${actual}${currentPath.slice(prefix.length)}${query ? `?${query}` : ''}${window.location.hash}`,
  );
}

function updateParams() {
  const matched = matchRoute();
  currentParams = matched?.params || {};
}

/**
 * Handle browser back/forward.
 */
function handlePopState() {
  if (window.location.pathname !== currentPath) leavePage(window.location.pathname);
  currentPath = window.location.pathname;
  currentQuery = new URLSearchParams(window.location.search);
  updateParams();
}

// Initialize
window.addEventListener('popstate', handlePopState);
updateParams();
