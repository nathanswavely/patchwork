import { describe, it, expect, beforeEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { setSiteMeta, setPageMeta, resetPageMeta } from '../lib/pageMeta.js';

// A share sheet reads og:title from the live page. The server writes it for
// the first page served and the app has to keep it true afterwards, or an
// event opened from another page is shared under that page's title.

const og = (name) => document.head.querySelector(`meta[property="og:${name}"]`)?.getAttribute('content');

describe('page title and preview tags follow the page', () => {
  beforeEach(() => {
    document.head.innerHTML = '<meta property="og:title" content="Annie | Quilt" />';
    setSiteMeta({ name: 'Quilt', description: 'A quilt.' });
    resetPageMeta();
  });

  it('replaces the title the server wrote for the first page', () => {
    setPageMeta({ title: 'Andrew Pauls', description: 'A show.' });
    expect(document.title).toBe('Andrew Pauls | Quilt');
    expect(og('title')).toBe('Andrew Pauls | Quilt');
    expect(og('description')).toBe('A show.');
    expect(document.head.querySelectorAll('meta[property="og:title"]').length).toBe(1);
  });

  it('goes back to the quilt when the page is left', () => {
    setPageMeta({ title: 'Andrew Pauls', description: 'A show.' });
    resetPageMeta();
    expect(document.title).toBe('Quilt');
    expect(og('title')).toBe('Quilt');
    expect(og('description')).toBe('A quilt.');
  });

  it('keeps a page title when the quilt name arrives after it', () => {
    setPageMeta({ title: 'Andrew Pauls' });
    setSiteMeta({ name: 'Renamed' });
    expect(document.title).toBe('Andrew Pauls | Renamed');
  });

  it('is cleared by the router and set by the pages that have a name', () => {
    const read = (p) => readFileSync(new URL(p, import.meta.url), 'utf8');
    expect(read('../stores/router.svelte.js')).toContain('resetPageMeta()');
    for (const p of ['../pages/EventDetail.svelte', '../components/PatchShell.svelte', '../components/PatchProfileHead.svelte']) {
      expect(read(p)).toContain('setPageMeta({');
    }
  });
});
