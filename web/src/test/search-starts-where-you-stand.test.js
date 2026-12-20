/**
 * Search starts where the person stands. Opened from My Quilt it searches My
 * Quilt and says so on a removable chip; opened from the whole quilt it
 * searches the whole quilt and shows no control. Source-text assertions, like
 * the rest of this suite: the rendering was checked in a running app.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'fs';
import { resolve, dirname } from 'path';
import { fileURLToPath } from 'url';

const here = dirname(fileURLToPath(import.meta.url));
const source = (rel) => readFileSync(resolve(here, '..', rel), 'utf8');

describe('the search corpus follows its scope', () => {
  const providers = source('lib/finderProviders.js');

  it('asks the tree and the events list for My Quilt by the parameter every other surface uses', () => {
    expect(providers).toMatch(/api\(`nodes\/tree\$\{scope === 'my' \? '\?scope=my' : ''\}`\)/);
    expect(providers).toMatch(/const mine = scope === 'my' \? '&scope=my' : '';/);
    expect(providers).toMatch(/events\?from=\$\{today\}\$\{mine\}&search=/);
  });

  it('finds patches followed on other quilts from their snapshots, and opens the remote patch card', () => {
    const fn = providers.match(/export function discoveryFinderProvider\(([\s\S]*?)\n\}/)[0];
    expect(fn).toMatch(/if \(scope === 'my'\) \{\n\s*for \(const f of remoteFollows\(\)/);
    expect(fn).toMatch(/href: `\/quilts\/\$\{host\}\/patches\/\$\{f\.node_slug\}`/);
    // Objects blend, places don't (docs/adr/024): no other quilt is fetched.
    expect(fn).not.toMatch(/fetch\(/);
  });
});

describe('the shell scopes search to where the person stands', () => {
  const shell = source('components/SocialShell.svelte');

  it('starts each search from the page scope, and never for a signed-out visitor', () => {
    expect(shell).toMatch(/\$effect\(\(\) => \{ searchScope = quiltScope; \}\);/);
    expect(shell).toMatch(/onOpen=\{\(\) => \{ searchScope = quiltScope; \}\}/);
    expect(shell).toMatch(/let effectiveSearchScope = \$derived\(isLoggedIn\(\) \? searchScope : 'local'\);/);
  });

  it('shows the chip only while searching My Quilt, on both mounts', () => {
    expect(shell.match(/scopeLabel=\{searchingMine \? 'My Quilt' : null\}/g)).toHaveLength(2);
    expect(shell.match(/onClearScope=\{\(\) => \{ searchScope = 'local'; \}\}/g)).toHaveLength(2);
  });

  it('widening the search does not move the page', () => {
    const clear = shell.match(/onClearScope=\{\(\) => \{([^}]*)\}\}/)[1];
    expect(clear).not.toMatch(/navigate/);
  });

  it('lands "show matches" on the quilt that was searched', () => {
    expect(shell).toMatch(/navigate\(scopedPath\('quilt', effectiveSearchScope\)\);/);
  });
});

describe('WorkspaceSearch: the scope line', () => {
  const src = source('components/WorkspaceSearch.svelte') + source('lib/finderResults.js');

  it('draws nothing without a scope label', () => {
    expect(src).toMatch(/let scoped = \$derived\(!!scopeLabel\);/);
    expect(src).toMatch(/\{#if scoped && variant === 'takeover'\}\n\s*\{@render scopeLine\(\)\}/);
    expect(src).toMatch(/\{#if scoped && variant !== 'takeover'\}\n\s*\{@render scopeLine\(\)\}/);
  });

  it('clears after the click has finished, so the removed chip is not read as a tap outside', () => {
    const fn = src.match(/function clearScope\(\) \{([\s\S]*?)\n  \}/)[1];
    expect(fn).toMatch(/setTimeout\(\(\) => \{\n\s*onClearScope\?\.\(\);\n\s*[^\n]*\n\s*inputEl\?\.focus\(\);\n\s*\}, 0\);/);
  });

  it('offers the wider search before suggesting a new patch', () => {
    expect(src).toMatch(/let hasSuggest = \$derived\(\n\s*!hasWiden && /);
    expect(src).toMatch(/Search \{widerLabel\} for “\{query\.trim\(\)\}”/);
  });

  it('never shows one provider\'s corpus or one search\'s answer under another', () => {
    expect(src).toMatch(/if \(loadedFrom !== from\) return;/);
    expect(src).toMatch(/remote\.q === trimmed && remote\.by === search/);
  });
});

describe('on a phone, search is a screen of its own', () => {
  const shell = source('components/SocialShell.svelte');
  const src = source('components/WorkspaceSearch.svelte');

  it('covers the whole screen, above the bar and the shelf', () => {
    const rule = shell.match(/\.mobile-search-bar \{([\s\S]*?)\}/g).find((r) => r.includes('position: fixed'));
    expect(rule).toMatch(/inset: 0;/);
    expect(rule).toMatch(/z-index: 70;/);
  });

  it('lists results edge to edge to the foot of the screen, not in a dropdown', () => {
    const rule = src.match(/\.finder-takeover \.finder-results \{([\s\S]*?)\}/)[1];
    expect(rule).toMatch(/bottom: 0;/);
    expect(rule).toMatch(/max-height: none;/);
    expect(rule).toMatch(/box-shadow: none;/);
  });

  it('puts the results flush under the scope line when there is one', () => {
    expect(src).toMatch(/\.finder-takeover\.finder-scoped \.finder-results \{\n\s*top: 108px;/);
  });
});
