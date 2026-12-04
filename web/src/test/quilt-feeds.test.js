/**
 * The events page offers the quilt's feeds
 * (docs/adr/2026-12-04-a-tag-and-the-quilt-keep-a-calendar.md).
 *
 * Asserted against source text: there is no Svelte render library here.
 * The panel was also read in a running app.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('SubscribeFeeds without a patch', () => {
  const src = source('components/SubscribeFeeds.svelte');

  it('addresses a tag feed by its encoded name', () => {
    expect(src).toContain('/api/v1/tags/${encodeURIComponent(tag)}');
  });

  it('falls back to the whole quilt', () => {
    expect(src).toMatch(/: `\$\{location\.origin\}\/api\/v1`/);
  });

  it('offers the handle only for a patch, the one thing with an actor', () => {
    expect(src.match(/\{#if handleAvailable && slug\}/g)).toHaveLength(2);
    expect(src).not.toMatch(/\{#if handleAvailable\}/);
  });
});

describe('the events page', () => {
  const src = source('pages/EventsPage.svelte');

  it('offers one tag feed per selected tag, and the quilt feed with none', () => {
    expect(src).toContain('let feedTags = $derived(getSelectedTags());');
    expect(src).toMatch(/\{#each feedTags as tag \(tag\)\}[\s\S]*<SubscribeFeeds \{tag\} \/>[\s\S]*\{:else\}\s*<SubscribeFeeds \/>/);
  });

  it('offers nothing on My Quilt, which has its own private calendar', () => {
    expect(src).toContain("{#if quiltScope !== 'my'}");
  });
});
