/**
 * A new account is told its profile is public, and a join sends the listing
 * choice with it (docs/adr/2026-12-07-joining-says-where-you-are-listed.md).
 *
 * Source-text assertions, like every frontend test here: there is no Svelte
 * render library in this project.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('PublicProfileNote', () => {
  const src = source('components/PublicProfileNote.svelte');
  const copy = src.slice(src.indexOf('<p'), src.indexOf('</p>'));

  it('says the profile is public, what it shows, and what it never shows', () => {
    expect(copy).toContain('Your profile is public.');
    expect(copy).toContain('the patches you are a member of');
    expect(copy).toContain('You can hide any membership.');
    expect(copy).toContain('Patches you follow are never shown.');
  });

  it('uses no em dash in the sentence a person reads', () => {
    expect(copy).not.toContain('—');
  });
});

// Signup has two doors, and both pick the username and display name the
// profile shows. One component, mounted under those fields on each, so the
// statement cannot be true on one door and stale on the other.
describe('both signup doors mount the note under the display name field', () => {
  for (const page of ['pages/SignupComplete.svelte', 'pages/InviteLanding.svelte']) {
    it(page, () => {
      const src = source(page);
      expect(src).toContain("import PublicProfileNote from '../components/PublicProfileNote.svelte';");
      expect(src).toMatch(/id="display-name"[\s\S]{0,260}<PublicProfileNote \/>/);
      expect(src.match(/<PublicProfileNote \/>/g)).toHaveLength(1);
    });
  }
});

// The choice travels in the join request itself. Joining first and hiding
// with a second call would list the person for the time between the two,
// and leave them listed if the second one failed.
describe('both join callers send the listing choice with the join', () => {
  for (const file of ['components/PatchRelationship.svelte', 'pages/UserSettingsPatches.svelte']) {
    it(file, () => {
      const src = source(file);
      expect(src).toMatch(/async function handleJoin\(message, listed = true\)/);
      expect(src).toMatch(/body: message \? \{ message, visible: listed \} : \{ visible: listed \}/);
      const join = src.slice(src.indexOf('async function handleJoin('));
      const body = join.slice(0, join.indexOf('\n  }\n'));
      expect(body).not.toMatch(/users\/me\/memberships/);
    });
  }

  it('leaves a follow alone: a follow is never listed, so it has nothing to choose', () => {
    const src = source('components/PatchRelationship.svelte');
    expect(src).toMatch(/body: \{ role: 'follower' \}/);
  });
});
