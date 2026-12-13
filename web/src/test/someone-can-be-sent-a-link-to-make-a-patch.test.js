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
});

describe('the page the link opens', () => {
  const page = shipped('pages/StartAPatch.svelte');
  it('carries no proof and reads nothing off its address', () => {
    expect(page).not.toMatch(/getQuery|token/);
  });
  it('asks for the address itself, through the one shared email round trip', () => {
    expect(page).toContain('const flow = createEmailLink(() => CREATOR_DESTINATION);');
    expect(page).toContain('<EmailLinkSent {flow} />');
    expect(page).not.toMatch(/api\(/);
  });
  it('makes no account where the quilt is closed or cannot send mail', () => {
    expect(page).toContain('let byInvitation = $derived(getInviteOnly() || !getEmailEnabled());');
    const closed = page.slice(page.indexOf('{:else if byInvitation}'), page.indexOf('{:else}', page.indexOf('{:else if byInvitation}')));
    expect(closed).toContain('New accounts here are by invitation.');
    expect(closed).not.toContain('flow.request');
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

describe('the way in for somebody who came to make a patch', () => {
  it('is the form with its first question already answered', async () => {
    const { CREATOR_DESTINATION, isCreatorDestination, creatorFormPath, inviteNext, creatorInviteUrl } =
      await import('../lib/creatorFlow.js');
    expect(CREATOR_DESTINATION).toBe('/patches/new?step=1');
    expect(isCreatorDestination('/patches/new?step=1')).toBe(true);
    expect(isCreatorDestination('/patches/new')).toBe(true);
    expect(isCreatorDestination('/patches/new-venue')).toBe(false);
    expect(isCreatorDestination('/patches/the-selvage/claim')).toBe(false);
    expect(isCreatorDestination(null)).toBe(false);
    expect(creatorFormPath('  Gallery Row & Co ')).toBe('/patches/new?step=1&name=Gallery%20Row%20%26%20Co');
    expect(creatorFormPath('')).toBe('/patches/new?step=1');
    // An invite's destination is a same-origin path or nothing.
    expect(inviteNext(new URLSearchParams('next=%2Fpatches%2Fnew%3Fstep%3D1'))).toBe('/patches/new?step=1');
    expect(inviteNext(new URLSearchParams('next=https%3A%2F%2Fevil.example'))).toBe('');
    expect(inviteNext(new URLSearchParams('next=%2F%2Fevil.example'))).toBe('');
    expect(inviteNext(new URLSearchParams(''))).toBe('');
    expect(creatorInviteUrl('https://q.example/invite/abc')).toBe('https://q.example/invite/abc?next=%2Fpatches%2Fnew%3Fstep%3D1');
  });

  for (const rel of ['pages/SignupComplete.svelte', 'pages/InviteLanding.svelte']) {
    describe(rel, () => {
      const src = shipped(rel);
      it('asks for the patch name only of a creator, with the shared field', () => {
        expect(src).toMatch(/\{#if creator\}\s*<CreatorPatchName bind:value=\{patchName\} disabled=\{submitting\} \/>\s*\{:else\}/);
      });
      it('tells everybody else that the account is a person, above the username', () => {
        expect(src).toMatch(/\{#if creator\}\s*<CreatorPatchName[^>]*\/>\s*\{:else\}\s*<PersonNotPatchNote \/>\s*\{\/if\}/);
        expect(src.indexOf('<PersonNotPatchNote />')).toBeLessThan(src.indexOf('id="username"'));
      });
      it('asks for the patch first, so the fields after it are plainly the person', () => {
        expect(src.indexOf('<CreatorPatchName')).toBeLessThan(src.indexOf('id="username"'));
        expect(src).toContain("This asks for two names: your patch's, and your own.");
      });
      it('says so, and refuses nothing, when the person types the patch name as their own', () => {
        // Each note sits under the field it is about.
        const u = src.indexOf("{#if creator && namedAfterPatch(patchName, username, '')}");
        const d = src.indexOf("{#if creator && namedAfterPatch(patchName, '', displayName)}");
        expect(u).toBeGreaterThan(src.indexOf('id="username"'));
        expect(u).toBeLessThan(src.indexOf('id="display-name"'));
        expect(d).toBeGreaterThan(src.indexOf('id="display-name"'));
        const submit = src.slice(src.indexOf('async function handleSubmit()'), src.indexOf('async function enrollPasskey()'));
        expect(submit).not.toContain('namedAfterPatch');
      });
      it('goes on to the form after the passkey choice, never before it', () => {
        expect(src).toMatch(/function goToDashboard\(\) \{\s*navigate\(creator \? creatorFormPath\(patchName\) : welcomePath\(/);
        // The form is reached from the buttons of the "You're in" screen only.
        expect(src.match(/creatorFormPath\(/g)).toHaveLength(1);
      });
    });
  }

  it('draws the two parts under their own headings, in the shared field', () => {
    const field = shipped('components/CreatorPatchName.svelte');
    expect(field.indexOf('>Your patch</h2>')).toBeGreaterThan(-1);
    expect(field.indexOf('>You</h2>')).toBeGreaterThan(field.indexOf('id="creator-patch-name"'));
    expect(field).toContain("Use your own name below, not the group's.");
  });

  it('says a group is a patch, in one shared note', () => {
    const note = shipped('components/PersonNotPatchNote.svelte');
    expect(note).toContain('This account is you, the person, not your band, venue or group.');
    // A username that reads like a place is the mistake this is against.
    expect(shipped('pages/SignupComplete.svelte')).not.toContain('gallery-row-gal');
  });

  it('knows a patch name however it was typed', async () => {
    const { namedAfterPatch } = await import('../lib/creatorFlow.js');
    expect(namedAfterPatch('The Loom & Shuttle', 'the-loom-shuttle', '')).toBe(true);
    expect(namedAfterPatch('The Loom & Shuttle', 'maria-lopez', 'The Loom and Shuttle')).toBe(false);
    expect(namedAfterPatch('Gallery Row', 'maria', 'gallery row')).toBe(true);
    expect(namedAfterPatch('Gallery Row', 'maria-lopez', 'Maria Lopez')).toBe(false);
    // Nothing typed yet, or too little to mean anything.
    expect(namedAfterPatch('', '', '')).toBe(false);
    expect(namedAfterPatch('Al', 'al', 'Al')).toBe(false);
  });

  it('holds the jump to the destination until the passkey choice was shown', () => {
    const src = shipped('pages/SignupComplete.svelte');
    const submit = src.slice(src.indexOf('async function handleSubmit()'), src.indexOf('async function enrollPasskey()'));
    expect(submit).toMatch(/if \(creator\) \{\s*localStorage\.removeItem\('patchwork_auth_redirect'\);/);
    expect(submit.indexOf("removeItem('patchwork_auth_redirect')")).toBeLessThan(submit.indexOf('await login()'));
  });

  it('keeps the way-back-in floor on the invite page for a creator too', () => {
    const src = shipped('pages/InviteLanding.svelte');
    expect(src).toContain('{#if hasWayBackIn}');
    expect(src).toContain('disabled={!recoverySaved}');
  });

  it('opens the form on the name typed at signup', () => {
    expect(shipped('pages/PatchForm.svelte')).toContain("(mode === 'create' ? getQuery().get('name') || '' : '')");
  });

  it('lets an admin make the invite lead there, changing nothing on the server', () => {
    const src = shipped('pages/AdminUsers.svelte');
    expect(src).toContain('let shownInviteUrl = $derived(inviteForCreator ? creatorInviteUrl(inviteUrl) : inviteUrl);');
    expect(src).toContain("They're coming to start a patch");
  });
});
