import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, resolve } from 'node:path';
import {
  parseInviteEmails, inviteLinkUrl, inviteLinkNote, emailInviteNote, MAX_INVITE_EMAILS,
} from '../lib/invitations.js';

// A patch can be joined by a link
// (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md).

const here = dirname(fileURLToPath(import.meta.url));
const source = (rel) => readFileSync(resolve(here, '..', rel), 'utf8');

describe('the email box', () => {
  it('takes a pasted list however it is separated, once each', () => {
    expect(parseInviteEmails(' A@example.org,b@example.org;\n c@example.org  a@example.org \n')).toEqual([
      'a@example.org', 'b@example.org', 'c@example.org',
    ]);
    expect(parseInviteEmails('')).toEqual([]);
  });

  it("caps a send at the server's own number", () => {
    expect(MAX_INVITE_EMAILS).toBe(10);
    const dialog = source('components/InviteDialog.svelte');
    expect(dialog).toContain('addresses.length > MAX_INVITE_EMAILS');
  });
});

describe('the link, as the admins read it', () => {
  it("is on this quilt's own origin, built from the server's path", () => {
    expect(inviteLinkUrl({ path: '/join/abc' }, 'https://quilt.example')).toBe('https://quilt.example/join/abc');
    expect(inviteLinkUrl(null, 'https://quilt.example')).toBe('');
  });

  it('says when it stops and how many joined by it', () => {
    expect(inviteLinkNote({ expires_at: '2026-12-17', use_count: 0 })).toMatch(/^On until .*17.*\. Nobody has joined by it yet\.$/);
    expect(inviteLinkNote({ expires_at: '2026-12-17', use_count: 1 })).toContain('1 person has joined by it.');
    expect(inviteLinkNote({ expires_at: '2026-12-17', use_count: 3 })).toContain('3 people have joined by it.');
    expect(inviteLinkNote(null)).toBe('');
  });

  it('names who emailed an invitation and when', () => {
    expect(emailInviteNote({ sent_at: '2026-12-10', invited_by: { display_name: 'Marisol' } })).toMatch(/^Emailed by Marisol, /);
    expect(emailInviteNote({})).toBe('Emailed');
  });
});

describe('the Invite button', () => {
  const members = source('pages/PatchMembers.svelte');

  it("is on the Members page, for the patch's admins only", () => {
    const button = members.indexOf('class="lt-btn lt-btn-primary lt-btn-sm invite-button"');
    expect(button).toBeGreaterThan(-1);
    const guard = members.lastIndexOf('{#if isAdmin}', button);
    expect(button - guard).toBeLessThan(80);
    // The dialog and the admins' reads are behind the same test.
    expect(members).toMatch(/\{#if isAdmin\}\s*<InviteDialog/);
    expect(members).toContain('if (slug && isAdmin) loadInvites();');
  });

  it('no longer promises a link the empty roster cannot give', () => {
    expect(members).not.toContain("Share your patch's invite link to grow your community.");
  });

  it('opens the same dialog from Roles and requests', () => {
    const settings = source('components/PatchMembersInvites.svelte');
    expect(settings).toContain('<InviteDialog');
    expect(settings).not.toContain('class="invite-form"');
  });
});

describe('the dialog', () => {
  const dialog = source('components/InviteDialog.svelte');

  it('offers email only where the quilt can send mail', () => {
    expect(dialog).toContain("...(emailEnabled ? [{ value: 'email', label: 'By email' }] : [])");
  });

  it('offers 1, 7 or 30 days and no link that never ends', () => {
    expect(dialog).toContain("{ value: 1, label: '1 day' }");
    expect(dialog).toContain("{ value: 7, label: '7 days' }");
    expect(dialog).toContain("{ value: 30, label: '30 days' }");
    expect(dialog.toLowerCase()).not.toContain('never');
  });

  it('says on every tab that nobody is added without choosing to', () => {
    expect(dialog).toContain("They're notified and join only if they accept.");
    expect(dialog).toContain('then choose whether to join');
    expect(dialog).toContain('can join');
  });

  it('carries no role control', () => {
    expect(dialog).not.toContain('<select');
    expect(dialog).not.toMatch(/as (an )?admin/i);
  });
});

describe("the page a link opens", () => {
  const page = source('pages/PatchInvite.svelte');
  const app = source('App.svelte');

  it('is public and stays put for somebody with no patches yet', () => {
    expect(source('lib/appRoutes.js')).toContain("addRoute('/join/:token', 'patchInvite');");
    // Standalone, and exempt from the onboarding redirect: a new account
    // coming back from signup has zero memberships by definition.
    expect(app).toMatch(/standaloneRoutes = new Set\(\[[^\]]*'patchInvite'/);
    expect(app).toMatch(/'patchContribute', 'patchInvite'\]\.includes\(routeName\)/);
  });

  it('joins only on a press, by POST, with the listing choice', () => {
    expect(page).toContain("api(`patch-invites/${token}/accept`, { method: 'POST', body: { visible: listed } })");
    // Reading the page is a GET and nothing else runs on load.
    const load = page.slice(page.indexOf('async function load('), page.indexOf('let node ='));
    expect(load).toContain('api(`patch-invites/${t}`)');
    expect(load).not.toContain('accept');
  });

  it('sends a signed-out reader to sign in and back here', () => {
    expect(page).toContain('redirect=${encodeURIComponent(here)}');
  });

  it('never offers an account on a quilt that takes them by invitation', () => {
    const closed = page.slice(page.indexOf('{:else if inviteOnly}'), page.lastIndexOf('{:else}'));
    expect(closed).toContain('Sign in');
    expect(closed).not.toContain('Create an account');
  });
});
