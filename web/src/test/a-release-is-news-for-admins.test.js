/**
 * The update notice and the What's new page
 * (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
 * There is no render library here, so these hold the wiring and the lines
 * the record draws: the notice lives on the admin Overview and offers no
 * way to update, and the page is linked only when it exists and tracks
 * nobody's reading.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('the update notice', () => {
  const overview = source('pages/AdminDashboard.svelte');

  it('is stated on the admin Overview from the overview payload', () => {
    expect(overview).toContain('overview?.update');
    expect(overview).toContain('is available. You run');
    expect(overview).toContain('Take a backup first.');
  });

  it('keeps the flags three-valued: a missing one is not read as false', () => {
    expect(overview).toContain('available.breaking === true');
    expect(overview).toContain('available.breaking === false');
    expect(overview).toContain('available.breaking == null');
  });

  it('turns the check on and off through the settings endpoint', () => {
    expect(overview).toContain("api('admin/settings', { method: 'PATCH', body: { update_check: on } })");
  });

  // Decision 6: it never updates anything. The only verbs here are the
  // switch and two links out.
  it('offers no way to update', () => {
    expect(overview).not.toMatch(/Update now|Install|Restart|Upgrade now/i);
    const calls = overview.match(/api\('[^']+'/g) || [];
    expect([...new Set(calls)].sort()).toEqual(["api('admin/overview'", "api('admin/settings'"]);
  });

  it('builds its outside links through httpHref', () => {
    expect(overview).toContain('href={httpHref(available.notes_url)}');
    expect(overview).toContain('href={httpHref(update.releases_url)}');
  });

  it('appears nowhere outside the admin panel', () => {
    for (const file of ['components/LabelFooter.svelte', 'pages/WhatsNew.svelte', 'stores/quilt.svelte.js']) {
      expect(source(file)).not.toContain('update_check');
      expect(source(file)).not.toContain('releases_url');
    }
  });
});

describe("the What's new page", () => {
  const page = source('pages/WhatsNew.svelte');
  const footer = source('components/LabelFooter.svelte');

  it('is routed at /whats-new', () => {
    const app = source('App.svelte');
    expect(source('lib/appRoutes.js')).toContain("addRoute('/whats-new', 'whatsNew');");
    expect(app).toMatch(/routeName === 'whatsNew'\}\s*<WhatsNew \/>/);
  });

  it('reads the public endpoint and says so when there is no page', () => {
    expect(page).toContain("api('whats-new')");
    expect(page).toContain('e.status === 404');
    expect(page).toContain('does not keep a What');
  });

  // Decision 10: empty is absent. Both footer variants link it, and only
  // behind the instance's own flag.
  it('is linked from both footer variants only when the page exists', () => {
    const links = footer.match(/\{#if whatsNew\}\s*<a href="\/whats-new"/g) || [];
    expect(links).toHaveLength(2);
    expect(footer).toContain('let whatsNew = $derived(getWhatsNew());');
    expect(source('stores/quilt.svelte.js')).toContain('data?.whats_new');
  });

  // Decision 9: nobody is told. No unread state, no badge, no memory of a
  // last visit, on the page or on its link.
  it('tracks nobody', () => {
    for (const src of [page, footer]) {
      expect(src).not.toMatch(/localStorage|sessionStorage|document\.cookie|lastVisit|last_visit|read_at|markRead|class="[^"]*(badge|dot)/);
    }
  });

  // Decision 11: signed by the quilt, never by a person.
  it('names no author', () => {
    expect(page).not.toMatch(/author|username|display_name/);
    expect(page).toContain('Written by the stewards of {instanceName}.');
  });

  it('is written in the admin panel beside the other steward-written pages', () => {
    const editor = source('pages/AdminLegal.svelte');
    expect(editor).toContain("api('admin/whats-new', {");
    expect(editor).toContain("api('admin/whats-new', { method: 'DELETE' })");
    expect(editor).toContain('<AIUseQuestion bind:value={whatsNewAi}');
    // The editor never loads over unsaved typing, and never sits empty over
    // a page that exists.
    expect(editor).toContain('exists !== !!whatsNewSaved');
  });
});
