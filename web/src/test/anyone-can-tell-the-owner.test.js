/**
 * The web half of docs/adr/2026-12-05-anyone-can-tell-the-owner.md: the
 * "Know whose it is? Send them a link" line on an unclaimed patch, the sheet
 * it opens, and the public page the link leads to. Source text only, so the
 * page has to be read in a browser as well.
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
    expect(app).toContain("addRoute('/patches/:slug/yours', 'patchForOwner');");
    expect(app).toMatch(/standaloneRoutes = new Set\(\[[^\]]*'patchForOwner'/);
    const gate = app.match(/let authRequired = \$derived\(([\s\S]*?)\);/)[1];
    expect(gate).not.toContain("'patchForOwner'");
  });
  it('is not bounced to onboarding for a signed-in person with no patches', () => {
    expect(app).toMatch(/if \(!\[[^\]]*'patchForOwner'[^\]]*\]\.includes\(routeName\)/);
  });
});

describe('the line on an unclaimed patch', () => {
  const head = shipped('components/PatchProfileHead.svelte');
  it('rides on the outreach switch and steps aside for a claimant', () => {
    expect(head).toContain('{#if outreachOn && !hasOpenClaim}');
    expect(head).toContain('Know whose it is? Send them a link');
    expect(head).toContain('let outreachOn = $derived(getOutreachEnabled());');
  });
  it('sits inside the unclaimed notice, never on a claimed patch', () => {
    const notice = head.slice(head.indexOf('{#if isUnclaimed}'), head.indexOf("{#if !isUnclaimed && liningStatus === 'diverged'}"));
    expect(notice).toContain('<TellTheOwner');
  });
});

describe('the switch', () => {
  const store = shipped('stores/quilt.svelte.js');
  it('is read from the public instance payload and starts off', () => {
    expect(store).toContain('let instanceOutreachEnabled = $state(false);');
    expect(store).toContain('if (data?.outreach_enabled !== undefined) instanceOutreachEnabled = data.outreach_enabled;');
  });
  it('follows the admin toggle without a reload', () => {
    expect(shipped('pages/AdminOutreach.svelte')).toContain('setOutreachEnabled(enabled);');
  });
});

describe('the sheet', () => {
  const sheet = shipped('components/TellTheOwner.svelte');
  it('hands over one fixed link per patch and sends nothing itself', () => {
    expect(sheet).toContain('`${window.location.origin}/patches/${slug}/yours`');
    expect(sheet).not.toMatch(/api\(/);
  });
  it('says the quilt messages nobody and the link proves nothing', () => {
    expect(sheet).toContain("won't message anyone for you");
    expect(sheet).toContain("doesn't let anyone claim the page without showing it's theirs");
  });
});

describe('the page the link opens', () => {
  const page = shipped('pages/PatchForOwner.svelte');
  it('reads only public data and carries no proof', () => {
    expect(page).toContain('api(`nodes/${s}`)');
    expect(page).not.toContain('claims/mine');
    expect(page).not.toMatch(/intro_token|getQuery/);
  });
  it('leads to the ordinary claim, through an owner-context signup when signed out', () => {
    expect(page).toContain('`/patches/${slug}/claim`');
    expect(page).toContain('`/login?context=owner&redirect=${encodeURIComponent(claimPath)}`');
  });
  it('does not offer signup on an invite-only quilt', () => {
    const closed = page.slice(page.indexOf('{:else if inviteOnly}'), page.indexOf('{:else}', page.indexOf('{:else if inviteOnly}')));
    expect(closed).toContain('New accounts on {instanceName} are by invitation.');
    expect(closed).not.toContain('claimHref');
  });
  it('says how to decline and how to be taken down', () => {
    expect(page).toContain('You can ignore this.');
    expect(page).toContain('nobody\n        is told whether you opened the link');
    expect(page).toContain('/label?write=person_or_post');
  });
  it('tells a visitor to a claimed patch so, rather than offering a claim', () => {
    const claimed = page.slice(page.indexOf('{:else if !unclaimed}'), page.indexOf('{:else}', page.indexOf('{:else if !unclaimed}')));
    expect(claimed).toContain('is already run by someone');
    expect(claimed).not.toContain('claimHref');
  });
});
