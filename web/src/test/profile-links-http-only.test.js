/**
 * A person's profile links are http(s) only at the href, as a patch's are
 * (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). The server half is
 * internal/handler/profile_links_test.go.
 *
 * Source-text assertions, like every frontend test here.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

// A profile's links are hrefs on a public page. They go through httpHref
// like a patch's (CLAUDE.md: "A new place that renders a stored address as
// an href goes through httpHref"); the profile used to render link.url raw.
describe('a profile link reaches an href only through httpHref', () => {
  const src = source('pages/UserProfile.svelte');

  it('builds its link list with httpHref and drops what does not pass', () => {
    expect(src).toContain("import { httpHref, linkHost } from '../lib/links.js';");
    expect(src).toContain('href: httpHref(l.url)');
    expect(src).toContain('.filter((l) => l.href)');
  });

  it('never binds a stored address to an href directly', () => {
    expect(src).not.toContain('href={link.url}');
    expect(src).not.toMatch(/href=\{[\w.]*\.url\}/);
  });
});
