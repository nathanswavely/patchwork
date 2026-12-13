/**
 * The navigation chrome as decided for GitHub issues 582 and 576.
 *
 * - The phone's bottom bar carries five items: Patches, Events, Discover,
 *   Search and Notifications (About stands in for Notifications for a
 *   signed-out visitor, who has none and has no user menu). It carried six.
 * - Dashboard is the person's own page and lives in the user menu at every
 *   width, so it is not a rail item on a desktop either.
 * - The bar has no "+". Adding is two rows of the user menu.
 * - Search stays in the bottom bar. A floating button was tried and the
 *   owner put it back.
 *
 * Source text only, like every frontend test here: what a phone actually
 * shows was read in a running app.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const source = (rel) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');
const shell = shellSource();
const bar = source('components/GlobalBar.svelte');

describe('the rail carries three places, and two more items on a phone', () => {
  const nav = shell.slice(shell.indexOf('<nav class="sidebar-rail"'), shell.indexOf('</nav>'));
  const items = shell.slice(shell.indexOf('const navItems = ['), shell.indexOf('function navHref'));

  it('lists Patches, Events and Discover, and nothing else', () => {
    expect([...items.matchAll(/id: '(\w+)'/g)].map((m) => m[1])).toEqual(['patches', 'events', 'discover']);
  });

  it('adds Search, and About signed out or Notifications signed in', () => {
    // The looped item, About, Search, Notifications: nothing else is a rail item.
    expect((nav.match(/class="rail-item[ "]/g) || []).length).toBe(4);
    expect(nav).toContain('class="rail-item rail-search"');
    expect(nav).toMatch(/\{#if isAuthChecked\(\) && !isLoggedIn\(\)\}[\s\S]*?href="\/about"/);
    expect(nav).toMatch(/\{#if isLoggedIn\(\)\}[\s\S]*?href="\/notifications"\s*class="rail-item rail-notif"/);
  });

  it('holds no Dashboard', () => {
    expect(shell).not.toContain("'/dashboard'");
    expect(shell).not.toContain('Gauge');
  });
});

describe('the user menu holds what left the rail and the bar', () => {
  const menu = bar.slice(bar.indexOf('class="lt-popover user-dropdown"'), bar.indexOf('<DisplayMenu />'));
  const at = (href) => menu.indexOf(`href="${href}"`);

  it('lists Dashboard for everyone, in a patch or not', () => {
    expect(menu).toMatch(/href="\/dashboard".*>Dashboard<\/a>/);
    // The row sits inside no condition: every {#if} above it is closed
    // again before it (the name's "Instance admin" line is one).
    const above = menu.slice(0, at('/dashboard'));
    expect((above.match(/\{#if/g) || []).length).toBe((above.match(/\{\/if\}/g) || []).length);
  });

  it('offers adding as two plain rows, with no submenu to open first', () => {
    expect(menu).toMatch(/href="\/patches\/new".*>Add a patch<\/a>/);
    expect(menu).toMatch(/href="\/events\/new".*>Add an event<\/a>/);
    expect(bar).not.toContain('ltMenu');
  });

  it('keeps the order: profile, Dashboard, Settings, the two Add rows, About, the Label', () => {
    const order = ['/users/{getUser()?.username}', '/dashboard', '/settings', '/patches/new', '/events/new', '/about', '/label'].map(at);
    expect(order.every((n) => n > -1)).toBe(true);
    expect([...order].sort((a, b) => a - b)).toEqual(order);
  });

  it('uses Liquid Textile’s menu rows', () => {
    for (const href of ['/dashboard', '/patches/new', '/events/new', '/about']) {
      expect(menu).toContain(`<a class="lt-menu-item" href="${href}"`);
    }
  });

  it('leaves no "+" in the bar', () => {
    expect(bar).not.toContain('Create new');
    expect(bar).not.toContain('new-menu-container');
    expect(bar).not.toMatch(/\bPlus\b/);
  });
});

// Search was moved out to a floating button and then put back by the owner
// (2026-12-09): it stays an item of the bottom bar and opens the same
// takeover it always did.
describe('search stays in the bottom bar on a phone', () => {
  it('is a rail item that toggles the takeover, and nothing floats', () => {
    expect(shell).toMatch(/class="rail-item rail-search"[\s\S]*?mobileSearchOpen = !mobileSearchOpen/);
    expect(shell).toContain("!e.target.closest('.rail-search')");
    // The takeover is a whole screen, so it carries its own way out.
    expect(shell).toMatch(/class="mobile-search-back"[\s\S]*?mobileSearchOpen = false/);
    expect(shell).not.toContain('search-fab');
  });

  it('is hidden on a desktop, which has the bar’s search slot', () => {
    expect(shell).toMatch(/\.rail-notif,\s*\.rail-search \{\s*display: none;/);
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
