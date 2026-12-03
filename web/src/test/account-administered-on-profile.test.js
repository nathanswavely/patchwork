/**
 * docs/adr/2026-12-03-an-account-is-administered-on-its-profile.md
 *
 * Admin → Users is a directory, and everything an instance admin can change
 * about a person is one card on that person's profile. There is no Svelte
 * render library in this project, so the wiring is asserted against source
 * text; the page was read in a browser for the rest.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('the profile, as an instance admin sees it', () => {
  const src = source('pages/UserProfile.svelte');

  it('reads the admin row from the admin endpoint, and only for an admin', () => {
    expect(src).toContain('let viewerIsAdmin = $derived(isAdmin());');
    expect(src).toMatch(/if \(viewerIsAdmin\) \{\s*try \{ row = await api\(`admin\/users\/by-username\/\$\{name\}`\);/);
    // The card is drawn from that row, never from the public profile, which
    // carries no email, role or trust and must not start to.
    expect(src).toContain('{#if adminRow}');
    expect(src).toContain('user={adminRow}');
  });

  it('loads again once the viewer is known to be an admin', () => {
    // The session is checked after first paint. An admin who opened the
    // page cold would otherwise get the public page and no card.
    expect(src).toMatch(/\$effect\(\(\) => \{[^}]*void viewerIsAdmin;[^}]*loadProfile\(\);/);
  });

  it('still opens for an admin when the account is suspended', () => {
    // The public read is a 404 for a suspended account. If the page gave up
    // there, the page that suspended somebody could never lift it.
    expect(src).toMatch(/if \(row\?\.suspended_at\) \{/);
    expect(src).toContain('username: row.username,');
    // And never asks for the public profile it knows is a 404: that would
    // put a red line in the console of a page that is working.
    const publicRead = src.indexOf('profile = await api(`users/${name}`);');
    const suspendedBranch = src.slice(src.indexOf('if (row?.suspended_at) {'), publicRead);
    expect(publicRead).toBeGreaterThan(0);
    expect(suspendedBranch.length).toBeGreaterThan(0);
    expect(suspendedBranch).not.toContain('api(`users/');
    expect(src).toContain('Suspended. Only instance admins can open this profile.');
    // And says nothing else was withheld: no "Nothing here yet" beside it.
    expect(src).toContain('{#if !suspended && adminOf.length === 0');
  });

  it('applies a change to the row it holds, without reloading', () => {
    expect(src).toContain('onChange={(changes) => { adminRow = { ...adminRow, ...changes }; }}');
  });

  it('starts the card afresh for each person', () => {
    // A role picked but not confirmed must not follow the admin from one
    // profile to the next: the page component is reused between them.
    expect(src).toMatch(/\{#key adminRow\.id\}\s*<UserAdminCard/);
  });
});

describe('UserAdminCard', () => {
  const src = source('components/UserAdminCard.svelte');

  it('says who can see it and links back to the list', () => {
    expect(src).toContain('Only instance admins see this.');
    expect(src).toContain('href="/admin/users"');
  });

  it('is one list of settings, words on the left and the control on the right', () => {
    // Liquid Textile's row for exactly this. Four of them, one per thing
    // an admin can change.
    expect(src.split('<div class="lt-setting">').length - 1).toBe(4);
    for (const name of ['Email', 'Instance role', 'Trusted contributor', 'Account']) {
      expect(src, `no row named ${name}`).toMatch(new RegExp(`class="setting-name"[^>]*>${name}<`));
    }
  });

  it('keeps the step-up gate on the two acts that need it', () => {
    expect(src).toMatch(/withStepUp\(\(\) => api\(`admin\/users\/\$\{user\.id\}\/email`, \{\s*method: 'PUT'/);
    expect(src).toMatch(/withStepUp\(\(\) => api\(`admin\/users\/\$\{user\.id\}`, \{\s*method: 'PATCH',\s*body: \{ role: newRole \}/);
    expect(src).toContain('<PasskeyNotice show={!hasPasskey}');
  });

  it('reports each change as the fields that changed', () => {
    for (const change of [
      'onChange({ email: data.email })',
      'onChange({ role: newRole })',
      'onChange({ trusted_contributor: on })',
      'onChange({ trusted_nodes: grants.filter((n) => n.id !== node.id) })',
      'onChange({ suspended_at: user.suspended_at ? null : new Date().toISOString() })',
    ]) {
      expect(src).toContain(change);
    }
  });

  it('does not offer to suspend the account that is signed in', () => {
    expect(src).toContain('{:else if !isSelf}');
  });
});
