/**
 * "Not following yet" (issue #579): one lens for a signed-in reader, on the
 * patch list and on Discover, that hides the patches they already follow,
 * belong to or run. The narrowing is pure and tested as such; the wiring is
 * asserted against source text, since this project has no Svelte render
 * library.
 */
import { describe, it, expect, beforeEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { socialHomeSource } from './socialHomeSource.js';
import { alreadyHeld, notFollowingYet } from '../lib/notFollowing.js';
import {
  getNotFollowingOnly,
  setNotFollowingOnly,
  toggleNotFollowingOnly,
  setSelectedTags,
  setSearchQuery,
  resetFilters,
} from '../stores/quilt.svelte.js';

const read = (p) => readFileSync(resolve(__dirname, '..', p), 'utf8');
const markup = (src) =>
  src
    .replace(/<script[\s\S]*?<\/script>/g, '')
    .replace(/<style[\s\S]*?<\/style>/g, '')
    .replace(/<!--[\s\S]*?-->/g, '');

describe('which patches the reader already holds', () => {
  it('counts a follow, a membership and an admin role alike', () => {
    for (const standing of ['follower', 'member', 'admin']) {
      expect(alreadyHeld({ id: 'a', viewer_standing: standing })).toBe(true);
      expect(alreadyHeld({ id: 'a' }, standing)).toBe(true);
    }
  });

  it('does not count a pending request, or no standing at all', () => {
    expect(alreadyHeld({ id: 'a', viewer_standing: 'pending' })).toBe(false);
    expect(alreadyHeld({ id: 'a' })).toBe(false);
    expect(alreadyHeld({ id: 'a' }, undefined)).toBe(false);
  });

  it('counts a patch followed on another quilt', () => {
    expect(alreadyHeld({ id: 'r', _source: 'https://other.example' })).toBe(true);
  });
});

describe('notFollowingYet', () => {
  // More than one page of anything: the lens runs over the whole list the
  // server sent, so the twenty-first patch is narrowed like the first.
  const patches = Array.from({ length: 45 }, (_, i) => ({
    id: `p${i}`,
    slug: `patch-${i}`,
    viewer_standing: i % 3 === 0 ? 'follower' : i % 3 === 1 ? 'member' : undefined,
  }));

  it('hides every held patch, however far down the list', () => {
    const left = notFollowingYet(patches);
    expect(left).toHaveLength(15);
    expect(left.every((p) => !p.viewer_standing)).toBe(true);
    expect(left.at(-1).id).toBe('p44');
  });

  it('takes standing from a role lookup too, for a surface that keeps one', () => {
    const roles = new Map([['patch-2', 'admin'], ['patch-44', 'follower']]);
    const left = notFollowingYet(patches, { roleOf: (p) => roles.get(p.slug) });
    expect(left.map((p) => p.id)).not.toContain('p2');
    expect(left.map((p) => p.id)).not.toContain('p44');
    expect(left).toHaveLength(13);
  });

  it('keeps a patch followed from the list while the lens is on', () => {
    const left = notFollowingYet(patches, { kept: new Set(['p0']) });
    expect(left.map((p) => p.id)).toContain('p0');
    expect(left).toHaveLength(16);
  });

  it('keeps the order it was given', () => {
    const left = notFollowingYet(patches).map((p) => p.id);
    expect(left).toEqual([...left].sort((a, b) => Number(a.slice(1)) - Number(b.slice(1))));
  });
});

describe('the lens in the store', () => {
  beforeEach(() => setNotFollowingOnly(false));

  it('is off until asked for', () => {
    expect(getNotFollowingOnly()).toBe(false);
    toggleNotFollowingOnly();
    expect(getNotFollowingOnly()).toBe(true);
  });

  it('is no part of the filter: Clear leaves it alone', () => {
    setNotFollowingOnly(true);
    setSelectedTags(['music']);
    setSearchQuery('choir');
    resetFilters();
    expect(getNotFollowingOnly()).toBe(true);
  });

  it('is not kept between visits or put in the address', () => {
    const store = read('stores/quilt.svelte.js');
    const block = store.slice(store.indexOf('let notFollowingOnly'), store.indexOf('// --- Chip collapse preference'));
    expect(block).not.toMatch(/localStorage|sessionStorage|location|URLSearchParams/);
  });
});

describe('the patch list', () => {
  const src = socialHomeSource();

  it('offers it to a signed-in reader on the whole quilt only', () => {
    expect(src).toContain("let notFollowingAvailable = $derived(isLoggedIn() && quiltScope !== 'my');");
    expect(src).toContain('let notFollowingActive = $derived(notFollowingAvailable && getNotFollowingOnly());');
    const button = markup(src).match(/\{#if notFollowingAvailable\}[\s\S]*?\{\/if\}/);
    expect(button).not.toBeNull();
    expect(button[0]).toContain('Not following yet');
    expect(button[0]).toContain('aria-pressed={getNotFollowingOnly()}');
    expect(button[0]).toContain('onclick={pressNotFollowing}');
  });

  it('narrows the whole ordered list, then lets the in-view lens narrow that', () => {
    expect(src).toMatch(/notFollowingActive \? notFollowingYet\(sorted, \{ kept: keptWhileNarrowed \}\) : sorted/);
    expect(src).toMatch(/return ordered\.filter\(p => ids\.has\(p\.id\)\)/);
  });

  it('reads standing from the unpaged tree, never from a page of a list', () => {
    expect(src).toContain("api(`nodes/tree${scope === 'my' ? '?scope=my' : ''}`)");
    const paged = JSON.parse(read('test/paged-endpoints.json')).endpoints;
    expect(paged).not.toContain('GET /api/v1/nodes/tree');
  });

  it('keeps a card followed under the lens, and says so when nothing is left', () => {
    expect(src).toContain('if (notFollowingActive && next) keptWhileNarrowed = new Set(keptWhileNarrowed).add(row.id);');
    expect(markup(src)).toMatch(/\{#if notFollowingActive && sorted\.length > 0 && ordered\.length === 0\}[\s\S]*You already follow every patch[\s\S]*Show them all/);
  });
});

describe('Discover', () => {
  const src = read('pages/Discover.svelte');

  it('shows the lens only to a signed-in reader', () => {
    const block = markup(src).match(/\{#if isLoggedIn\(\)\}\s*<div class="lens-row">[\s\S]*?<\/div>\s*\{\/if\}/);
    expect(block).not.toBeNull();
    expect(block[0]).toContain('Not following yet');
    expect(src).toContain('let notFollowingActive = $derived(isLoggedIn() && getNotFollowingOnly());');
  });

  it('narrows both lists it draws, from every patch on the quilt', () => {
    expect(src).toContain("notFollowingYet(allPatches, { roleOf: (p) => roles.get(p.slug), kept: keptWhileNarrowed })");
    expect(src).toMatch(/\? \[\.\.\.pool\]\s*: pool\.filter\(matchesInterests\)/);
    expect(src).toContain('return pool.filter((p) => !matchesInterests(p)).sort(byWhatIsHappening);');
    // The count of what the reader follows is not narrowed with the list.
    expect(src).toContain('[...allPatches].filter((p) => isFollowing(p.slug)).length');
  });

  it('reads every membership, not the first page of them', () => {
    const store = read('stores/memberships.svelte.js');
    expect(store).toContain('allMyMemberships()');
  });

  it('sits in the funnel sheet on a phone, not in the header', () => {
    // Nathan, 2026-12-14: the header should not fill with chips as lenses
    // are added, and the phone already has one filter button.
    const home = socialHomeSource();
    expect(home).toContain('class="list-control sheet-on-phone"');
    expect(home).toContain("offerNotFollowingInSheet(winW <= 768 && mobileView === 'list' && notFollowingAvailable)");
    const mobile = home.slice(home.lastIndexOf('@media (max-width: 768px)'));
    expect(mobile).toMatch(/\.sheet-on-phone \{\s*display: none;/);

    const sheet = read('components/ShellSheets.svelte');
    expect(sheet).toContain('{#if getNotFollowingInSheet()}');
    expect(sheet).toContain('aria-pressed={getNotFollowingOnly()} onclick={toggleNotFollowingOnly}');
    // The one button's badge counts it; there is no second button.
    expect(sheet).toContain('getActiveFilterCount() + getSheetLensCount()');
    expect(sheet.match(/class="filter-fab"/g)).toHaveLength(1);
  });
});
