/**
 * You in this patch (GitHub issue 567): one sheet for what a person
 * controls about themselves in one patch, opened from the patch and from
 * Settings, My Patches.
 *
 * Source text only, like every frontend test here. The sheet was also read
 * in a running app as an admin, a member and a follower.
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

const sheet = shipped('components/YouInPatchSheet.svelte');
const page = shipped('pages/UserSettingsPatches.svelte');
const rel = shipped('components/PatchRelationship.svelte');

describe('one component, two doors', () => {
  it('is mounted by the standing menu and by My Patches, and nowhere re-implemented', () => {
    expect(rel).toContain('<YouInPatchSheet');
    expect(page).toContain('<YouInPatchSheet');
    // The writes live in the sheet. Neither door keeps a copy.
    for (const door of [rel, page]) {
      expect(door).not.toContain('patch_name:');
      expect(door).not.toContain('contact-shares');
      expect(door).not.toContain('notification-level`');
    }
  });

  it('opens on the caller\'s own active row from the patch', () => {
    expect(rel).toContain("getMemberships().find((m) => m.node_slug === slug && m.status === 'active')");
    expect(rel).toMatch(/\{#if ownRow\}\s*<button class="lt-menu-item" onclick=\{\(\) => \{ youSheetOpen = true; \}\}>You in this patch<\/button>/);
  });
});

describe('the preview is the member list\'s row', () => {
  it('shows the typed name before it is saved, and the handle only beside another name', () => {
    expect(sheet).toContain('let shownName = $derived(nameValue.trim() || accountName);');
    expect(sheet).toMatch(/\{#if goesByAnother\}\s*<span class="lt-muted">@\{user\?\.username\}<\/span>/);
  });

  it('carries the role and a title, and says when the membership is hidden', () => {
    expect(sheet).toContain('<span class="lt-pill">{m.role}</span>');
    expect(sheet).toContain('<span class="lt-pill you-title-mark">{m.title}</span>');
    expect(sheet).toMatch(/\{#if !m\.visible\}\s*<p class="lt-muted you-note">Hidden from your profile and the public member list\./);
  });
});

describe('each control writes when it is changed', () => {
  it('saves the name on blur and on Enter, and says a refusal under the field', () => {
    expect(sheet).toContain('onblur={saveName}');
    expect(sheet).toContain("if (e.key === 'Enter') { e.preventDefault(); saveName(); }");
    expect(sheet).toContain('<span class="lt-error-text">{nameError}</span>');
    // The refusal is the server's sentence and stays beside the field: no
    // toast at the bottom of the page for it.
    const save = sheet.slice(sheet.indexOf('async function saveName()'), sheet.indexOf('function useAccountName()'));
    expect(save).toContain('nameError = e.message');
    expect(save).not.toContain('showToast');
  });

  it('does not write a name that has not changed', () => {
    expect(sheet).toContain("if (next === (m.patch_name || '')) {");
  });

  it('never sets a title: the holder may only hand one back', () => {
    expect(sheet).toContain("body: { title: '' }");
    expect(sheet.match(/\btitle:/g)).toHaveLength(1);
  });

  it('states the patch\'s own member-list setting beside the listing switch', () => {
    expect(sheet).toContain('This patch does not publish its member list.');
    expect(sheet).toContain('This patch publishes only its admins.');
  });
});

describe('a follower gets the short sheet', () => {
  it('keeps the name, listing, contact and title inside the room gate', () => {
    const open = [...sheet.matchAll(/\{#if inRoom\}/g)].length;
    expect(open).toBe(2);
    const notifications = sheet.indexOf('<PatchNotificationLevel');
    const before = sheet.slice(0, notifications);
    // The notification setting sits outside both gates: everyone holding an
    // active row has one.
    const opened = (before.match(/\{#if inRoom\}/g) || []).length;
    expect(opened).toBe(1);
    expect(before.slice(before.lastIndexOf('{#if inRoom}'))).toMatch(/\n    \{\/if\}\n/);
  });
});

describe('My Patches is a list again', () => {
  it('has no per-setting pills left', () => {
    expect(page).not.toContain('vis-toggle');
    expect(page).not.toContain('Name here:');
    expect(page).not.toContain('Contact: ');
  });

  it('says in one line what is set, and only what differs from the default', () => {
    expect(page).toContain('if (m.patch_name) parts.push(`Goes by ${m.patch_name}`);');
    expect(page).toContain("if (!m.visible) parts.push('Not listed publicly');");
    expect(page).toContain("if (level === 'nothing') parts.push('Notifications off');");
  });

  it('reads the quieted patches from the one list of them', () => {
    expect(page).toContain("api('users/me/patch-notification-levels')");
  });
});
