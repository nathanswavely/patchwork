/**
 * The web half of docs/adr/2026-12-13-someone-can-be-sent-a-link-to-make-a-
 * patch.md: Welcome's door to the creation form, and the public page at
 * /start. Source text only, so both have to be read in a browser as well.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function shipped(rel) {
  return readFileSync(resolve(__dirname, '..', rel), 'utf8')
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^[ \t]*\/\/.*$/gm, '');
}

describe('the route', () => {
  const app = shipped('App.svelte');
  it('is registered, public and standalone', () => {
    expect(shipped('lib/appRoutes.js')).toContain("addRoute('/start', 'patchStart');");
    expect(app).toMatch(/standaloneRoutes = new Set\(\[[^\]]*'patchStart'/);
    const gate = app.match(/let authRequired = \$derived\(([\s\S]*?)\);/)[1];
    expect(gate).not.toContain("'patchStart'");
  });
  it('is not bounced to onboarding for a signed-in person with no patches', () => {
    expect(app).toMatch(/if \(!\[[^\]]*'patchStart'[^\]]*\]\.includes\(routeName\)/);
  });
});

describe("Welcome's door", () => {
  const welcome = shipped('pages/Welcome.svelte');
  it('opens the form and dismisses onboarding first', () => {
    const fn = welcome.match(/function handleCreate\(\) \{([\s\S]*?)\n  \}/)[1];
    expect(fn.indexOf('dismissOnboarding(user?.id)')).toBeGreaterThan(-1);
    expect(fn.indexOf("navigate('/patches/new')")).toBeGreaterThan(fn.indexOf('dismissOnboarding'));
  });
  it('is offered only to somebody with nowhere particular to go', () => {
    const carried = welcome.slice(welcome.indexOf('{#if next}'), welcome.indexOf('{:else}', welcome.indexOf('{#if next}')));
    expect(carried).not.toContain('handleCreate');
    expect(welcome).toContain('Here to create a patch?');
  });
  it('names the form on the button when the form is where they were headed', () => {
    expect(welcome).toContain("let nextCreates = $derived(next.split('?')[0] === '/patches/new');");
    expect(welcome).toContain("{nextCreates ? 'Create your patch' : 'Continue'}");
  });
});

describe('the page the link opens', () => {
  const page = shipped('pages/StartAPatch.svelte');
  it('carries no proof and asks the server nothing', () => {
    expect(page).not.toMatch(/api\(|getQuery|token/);
  });
  it('leads to the ordinary form, through a create-context signup when signed out', () => {
    expect(page).toContain("const formPath = '/patches/new';");
    expect(page).toContain('`/login?context=create&redirect=${encodeURIComponent(formPath)}`');
    expect(shipped('pages/Login.svelte')).toContain("query.get('context') === 'create'");
  });
  it('does not offer signup on an invite-only quilt', () => {
    const closed = page.slice(page.indexOf('{:else if inviteOnly}'), page.indexOf('{:else}', page.indexOf('{:else if inviteOnly}')));
    expect(closed).toContain('New accounts here are by invitation.');
    expect(closed).not.toContain('createHref');
  });
  it('hands the explaining to About and the lining (docs/adr/068)', () => {
    expect(page).toContain('href="/about"');
    expect(page).toContain('href="/lining"');
    // A doorway: one sentence of orientation and no list of what a patch does.
    expect(page).not.toMatch(/<ul|<ol|<h2/);
  });
  it('offers the link to copy only to a signed-in reader', () => {
    const offer = page.slice(page.lastIndexOf('{#if isLoggedIn()}'));
    expect(offer).toContain('Send them this page.');
    expect(offer).toContain('onclick={copyLink}');
    expect(page).toContain('`${window.location.origin}/start`');
  });
});
