/**
 * The moderation log
 * (docs/adr/2026-12-08-a-room-can-read-what-its-admins-did-to-keep-order.md):
 * the room's own page, read past its first page, and never naming whose words
 * were taken down. Source-text checks; the rendering was looked at in a
 * browser.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { workspaceUpLink } from '../lib/patchWorkspace.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('The moderation log page', () => {
  const page = source('pages/PatchModerationLog.svelte');

  it('is its own route in the patch workspace, behind sign-in', () => {
    const app = source('App.svelte');
    expect(source('lib/appRoutes.js')).toMatch(/addRoute\('\/patches\/:slug\/moderation', 'patchModerationLog'\)/);
    expect(app).toMatch(/if \(name === 'patchModerationLog'\) return 'noticeboard';/);
    expect(app).toMatch(/'patchNotice', 'patchModerationLog',\n\s+'adminDashboard'/);
  });

  it('goes up to the noticeboard it is reached from', () => {
    expect(workspaceUpLink('patchModerationLog', 'p')).toEqual({ href: '/patches/p/noticeboard', label: 'Noticeboard' });
    expect(source('pages/PatchNoticeboard.svelte')).toMatch(/\/patches\/\$\{slug\}\/moderation/);
  });

  it('asks only from inside the room', () => {
    expect(page).toMatch(/membershipRole === 'member' \|\| membershipRole === 'admin'/);
    expect(page).toMatch(/if \(slug && inRoom\) load\(\)/);
  });

  it('says an instance admin acted from outside without naming one', () => {
    // docs/adr/023: the server sends no name for them, and the page never
    // reaches for one.
    expect(page).toMatch(/e\.by_instance_admin \? 'An instance admin'/);
  });

  it('keeps the loaded entries when an older page fails', () => {
    // A failure on "Older entries" is said beside the button; only a failed
    // first load replaces the list with an error.
    expect(page).toMatch(/if \(after\) moreError = /);
    expect(page).toMatch(/\{#if moreError\}<p class="lt-error-text">\{moreError\}<\/p>\{\/if\}/);
  });

  it('reads past the first page and states its earliest entry', () => {
    expect(page).toMatch(/nextCursor = data\.next_cursor/);
    expect(page).toMatch(/after=\$\{encodeURIComponent\(after\)\}/);
    expect(page).toMatch(/earliest = data\.earliest_at/);
    expect(page).toMatch(/Earliest entry:/);
  });

  it('never reads an author or a report off an entry', () => {
    expect(page).not.toMatch(/author/);
    expect(page).not.toMatch(/reporter|report_id/);
  });
});
