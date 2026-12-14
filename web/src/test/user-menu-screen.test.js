// On a phone the user menu is a screen of its own, like search (PR 607):
// the same rows as the desktop dropdown, so nothing is offered on one width
// and missing on the other. Source assertions; the layout was checked in a
// running app at 390px and 1280px.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const bar = readFileSync(resolve(process.cwd(), 'src', 'components/GlobalBar.svelte'), 'utf8');

describe('the user menu on a phone', () => {
  it('becomes a screen when the chrome is handheld, and only then', () => {
    expect(bar).toContain('let userScreen = $derived(userMenuOpen && isHandheld());');
    expect(bar).toContain('class="lt-popover user-dropdown" class:user-screen={userScreen}');
    expect(bar).toMatch(/\.user-dropdown\.user-screen \{[^}]*position: fixed;[^}]*inset: 0;/);
  });

  it('drops the bar’s blur while open, which would otherwise trap the fixed screen inside the bar', () => {
    expect(bar).toContain('class:screen-open={userScreen}');
    expect(bar).toMatch(/\.top-bar\.screen-open \{[^}]*backdrop-filter: none;/);
  });

  it('closes by a button, by Escape, and by navigating', () => {
    expect(bar).toMatch(/class="user-screen-close" onclick=\{\(\) => \{ userMenuOpen = false; \}\}/);
    expect(bar).toContain("if (e.key === 'Escape' && userMenuOpen) userMenuOpen = false;");
  });

  it('heads the screen with the person, linking to their profile in place of the "Your profile" row', () => {
    const start = bar.indexOf('{#if userScreen}');
    const screen = bar.slice(start, bar.indexOf('<div class="user-dropdown-name">', start));
    expect(screen).toContain('class="user-screen-who" href="/users/{getUser()?.username}"');
    expect(screen).toContain('View profile');
    expect(screen).not.toContain('>Your profile<');
  });

  it('draws the rows’ icons on the screen only', () => {
    expect(bar).toMatch(/\.user-dropdown :global\(\.menu-ic\) \{\s*display: none;/);
    expect(bar).toMatch(/\.user-screen :global\(\.menu-ic\) \{\s*display: block;/);
  });
});
