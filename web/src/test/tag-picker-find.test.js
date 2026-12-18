/**
 * The tag picker lists tags with the quilt's own tag finder, in its picking
 * mode: the most-worn tags, then "N more", which opens the field and the
 * whole list in place. Sixty chips on the page had become a wall.
 *
 * Asserted against source text, since nothing here renders.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const source = (rel) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');
const picker = source('components/TagPicker.svelte');
const finder = source('components/TagFinder.svelte');

describe('TagPicker: the list is the quilt\'s tag finder', () => {
  it('hands the finder its own tags and takes each pick', () => {
    expect(picker).toMatch(/<TagFinder[\s\S]*?tags=\{availableNames\}[\s\S]*?onPick=\{add\}[\s\S]*?limit=\{UP_FRONT\}/);
    expect(picker).not.toMatch(/<input/);
  });

  it('lists what is not picked yet, in the quilt\'s usage order', () => {
    expect(picker).toContain('getRankedTags().filter(t => !selected.includes(t))');
  });

  it('offers the new-word button only for a word the vocabulary lacks', () => {
    expect(picker).toMatch(/\{#if showNewWord\}\s*\{#if isNewWord\}\s*<button/);
    expect(picker).toContain('onNoMatch={showNewWord ? addNewWord : null}');
  });
});

describe('TagFinder: picking mode', () => {
  it('never touches the quilt\'s filter while picking', () => {
    expect(finder).toMatch(/if \(picking\) onPick\(tag\);\s*else toggleTag\(tag\);/);
    expect(finder).toContain('picking ? 0 : getActiveFilterCount()');
    expect(finder).toContain('!picking && getSelectedTags().includes(tag)');
  });

  it('starts with a few tags and opens into the field and the whole list', () => {
    expect(finder).toContain('open ? findTags(all, find) : all.slice(0, limit)');
    expect(finder).toMatch(/\{all\.length - limit\} more/);
  });

  it('is always open as a filter, which passes no limit', () => {
    expect(finder).toContain('!limit || opened || all.length <= limit');
    for (const f of ['components/FilterChips.svelte', 'components/FilterFunnel.svelte']) {
      expect(source(f)).toContain('<TagFinder />');
    }
  });
});
