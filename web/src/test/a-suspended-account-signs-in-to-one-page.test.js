/**
 * The web half of
 * docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md. The page
 * may call only the routes the server lets a suspended session reach, so the
 * list is read from internal/middleware/auth.go itself. Source text only.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const read = (rel) => readFileSync(resolve(__dirname, '..', rel), 'utf8');

function serverAllowlist() {
  const go = read('../../internal/middleware/auth.go');
  const block = go.slice(go.indexOf('var suspendedRoutes'), go.indexOf('}', go.indexOf('var suspendedRoutes')));
  return [...block.matchAll(/"(GET|POST|PUT|PATCH|DELETE) \/api\/v1\/([^"]+)"/g)].map((m) => `${m[1]} ${m[2]}`);
}

describe('the suspension page', () => {
  const page = read('pages/Suspended.svelte');

  it('calls nothing the server would refuse it', () => {
    const allowed = new Set(serverAllowlist());
    expect(allowed.size).toBeGreaterThan(5);
    const calls = [...page.matchAll(/api\('([^']+)'(?:,\s*\{\s*method:\s*'(\w+)')?/g)]
      .map((m) => `${m[2] || 'GET'} ${m[1]}`);
    calls.push(...[...page.matchAll(/fetch\('\/api\/v1\/([^']+)'/g)].map((m) => `GET ${m[1]}`));
    expect(calls.length).toBeGreaterThan(3);
    for (const c of calls) expect(allowed, c).toContain(c);
  });

  it('offers the four things', () => {
    for (const s of ['Download my data', 'Ask the stewards to reconsider', 'Delete my account', 'Sign out']) {
      expect(page).toContain(s);
    }
  });
});

describe('the app gives way to it', () => {
  it('is mounted through Root, which shows the page for a suspended session', () => {
    expect(read('main.js')).toContain('mount(Root,');
    const root = read('Root.svelte');
    expect(root).toMatch(/isSuspended\(\) && !onLegalPage/);
  });

  it('treats a suspended account as signed out everywhere else', () => {
    expect(read('stores/auth.svelte.js')).toContain("return user !== null && !user.suspended_at;");
  });
});
