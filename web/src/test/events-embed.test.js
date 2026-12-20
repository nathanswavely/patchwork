/**
 * The events embed's snippet
 * (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md).
 *
 * The snippet builder is a plain function and is run. The component and
 * the settings page are asserted against source text: there is no Svelte
 * render library here. Both were also read in a running app.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { embedSnippet, embedUrl } from '../lib/embed.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('embedUrl', () => {
  it('addresses the framed page, not the API', () => {
    expect(embedUrl('https://quilt.example', 'the-selvage'))
      .toBe('https://quilt.example/embed/patches/the-selvage/events');
  });

  it('carries a theme and the identity color only when they are well formed', () => {
    expect(embedUrl('https://q.example', 's', { theme: 'dark', accent: '#B5523A' }))
      .toBe('https://q.example/embed/patches/s/events?theme=dark&accent=b5523a');
    expect(embedUrl('https://q.example', 's', { theme: 'sepia', accent: 'red' }))
      .toBe('https://q.example/embed/patches/s/events');
  });
});

describe('embedSnippet', () => {
  const html = embedSnippet('https://quilt.example', 'the-selvage', 'Selvage "& Sons"', { accent: '#b5523a' });

  it('is one iframe and no script', () => {
    expect(html).toMatch(/^<iframe [^<]*><\/iframe>$/);
    expect(html).not.toMatch(/<script/i);
  });

  it('is sandboxed with neither scripts nor the frame’s own origin', () => {
    expect(html).toContain('sandbox="allow-popups allow-popups-to-escape-sandbox"');
    expect(html).not.toContain('allow-scripts');
    expect(html).not.toContain('allow-same-origin');
  });

  it('does not tell the quilt which page it sits on', () => {
    expect(html).toContain('referrerpolicy="no-referrer"');
  });

  it('escapes the patch name in its title', () => {
    expect(html).toContain('title="Upcoming events from Selvage &quot;&amp; Sons&quot;"');
  });
});

describe('where the snippet is offered', () => {
  const settings = source('pages/PatchSettingsInfo.svelte');

  it('is Patch Settings, for a public patch only', () => {
    expect(settings).toMatch(/\{#if currentVisibility === 'public'\}[\s\S]{0,200}Events on your website[\s\S]{0,120}<EmbedSnippet \{slug\} \{node\} \/>/);
  });

  it('is nowhere else', () => {
    for (const file of ['components/SubscribeFeeds.svelte', 'components/PatchOverflow.svelte', 'components/PatchBarMenu.svelte', 'components/ShareLink.svelte']) {
      expect(source(file)).not.toContain('EmbedSnippet');
    }
  });

  it('passes the patch’s identity color and stores nothing', () => {
    const src = source('components/EmbedSnippet.svelte');
    expect(src).toContain('identityColorForPatch(node)');
    expect(src).not.toMatch(/localStorage|sessionStorage|api\(/);
  });
});
