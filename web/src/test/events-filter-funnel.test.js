import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const read = (...p) => readFileSync(resolve(process.cwd(), 'src', ...p), 'utf8');

// The Events page showed the first tags that fit and "N more", and people
// read the tags that happened to fit as filters already on.
describe('the Events page tag filter', () => {
  const page = read('pages', 'EventsPage.svelte');
  const funnel = read('components', 'FilterFunnel.svelte');

  it('is the funnel, not a row of tags', () => {
    expect(page).toMatch(/<FilterFunnel[\s>]/);
    expect(page).not.toContain('FilterChips');
  });

  it('reuses the funnel button and the sheet body', () => {
    expect(funnel).toMatch(/<FunnelButton\s+label="Filter"/);
    expect(funnel).toMatch(/\{#if open\}[\s\S]*?<TagFinder \/>/);
  });

  it('shows only the filters in force, each of which takes itself off', () => {
    expect(funnel).toMatch(/\{#if count > 0\}\s*<div class="funnel-active"/);
    expect(funnel).toMatch(/\{#each getSelectedTags\(\) as tag \(tag\)\}[\s\S]*?aria-label="Remove \{tag\}"[\s\S]*?onclick=\{\(\) => toggleTag\(tag\)\}/);
    expect(funnel).toMatch(/onclick=\{resetFilters\}>Clear</);
    expect(funnel).not.toContain('getRankedTags');
  });
});
