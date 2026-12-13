/**
 * A component tag that nothing declares builds without complaint and
 * throws when the page is opened. The source-text suite cannot see that,
 * and a split that moves markup into new files is exactly how an import
 * gets left behind: EventForm shipped three such tags in the pull request
 * that added this file, and only a browser found them.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'fs';
import { resolve, join } from 'path';

const SRC = resolve(process.cwd(), 'src');

function svelteFiles(dir) {
  const out = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) {
      if (name !== 'vendor' && name !== 'test') out.push(...svelteFiles(p));
    } else if (name.endsWith('.svelte')) out.push(p);
  }
  return out;
}

export function undeclaredTags(source) {
  const scripts = [...source.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)];
  const script = scripts.map((m) => m[1]).join('\n');
  let markup = source;
  for (const m of scripts) markup = markup.replace(m[0], '');
  markup = markup.replace(/<style[^>]*>[\s\S]*?<\/style>/g, '').replace(/<!--[\s\S]*?-->/g, '');
  const used = new Set([...markup.matchAll(/<([A-Z][A-Za-z0-9]*)[\s/>]/g)].map((m) => m[1]));
  return [...used].filter((name) => {
    const word = new RegExp(`\\b${name}\\b`);
    if (word.test(script)) return false;
    // Declared in the markup: {@const Icon = ...}, {#each xs as Icon}, {#snippet row(Icon)}.
    const local = new RegExp(`\\{@const\\s+${name}\\b|\\{#each[^}]*\\bas\\b[^}]*\\b${name}\\b|\\{#snippet[^}]*\\b${name}\\b`);
    return !local.test(markup);
  }).sort();
}

describe('every component tag names something the file declares', () => {
  it('finds a tag with no import', () => {
    expect(undeclaredTags('<script>\n  import A from "./A.svelte";\n</script>\n<A /><B />')).toEqual(['B']);
    expect(undeclaredTags('{#each items as item}{@const Icon = item.icon}<Icon />{/each}')).toEqual([]);
  });

  for (const file of svelteFiles(SRC)) {
    const rel = file.slice(SRC.length + 1);
    it(rel, () => {
      expect(undeclaredTags(readFileSync(file, 'utf8'))).toEqual([]);
    });
  }
});
