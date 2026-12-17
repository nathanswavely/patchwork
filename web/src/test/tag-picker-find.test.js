/**
 * The tag picker finds a tag by typing and keeps the whole vocabulary
 * behind "Show all tags": sixty chips on the page had become a wall.
 *
 * Asserted against source text, since nothing here renders.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const picker = readFileSync(resolve(process.cwd(), 'src', 'components/TagPicker.svelte'), 'utf8');

describe('TagPicker: one field finds a tag', () => {
  it('uses the Events filter\'s find rule', () => {
    expect(picker).toContain("import { findTags } from '../lib/tagFind.js'");
    expect(picker).toMatch(/findTags\(available\.map\(t => t\.name\)/);
  });

  it('shows no list until somebody types or asks for all of it', () => {
    expect(picker).toMatch(/if \(!draft\.trim\(\)\) return showAll \? available : \[\];/);
    expect(picker).toMatch(/let showAll = \$state\(false\)/);
  });

  it('has one text field, which also takes the new word', () => {
    expect(picker.match(/<input/g)).toHaveLength(1);
    expect(picker).toContain("placeholder={showNewWord ? 'Find or add a tag' : 'Find a tag'}");
  });

  it('offers the new-word button only for a word the vocabulary lacks', () => {
    expect(picker).toMatch(/\{#if showNewWord\}\s*\{#if isNewWord\}\s*<button/);
  });

  it('takes the first match on Enter before it adds a word', () => {
    const fn = picker.slice(picker.indexOf('function onFieldKeydown'), picker.indexOf('async function addNewWord'));
    expect(fn.indexOf('add(shown[0].name)')).toBeGreaterThan(-1);
    expect(fn.indexOf('add(shown[0].name)')).toBeLessThan(fn.indexOf('addNewWord()'));
  });
});
