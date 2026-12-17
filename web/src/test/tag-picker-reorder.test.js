/**
 * Reordering a patch's picked tags in the tag picker.
 *
 * The order was always stored (node_tags.position, docs/adr/021) and read by
 * the patch page, the list cards and the default motif, but the only way to
 * change it was to remove tags and add them back. Reorder, a text link in the
 * Tags heading, puts two arrows in each picked chip, and each half of the
 * chip is the target for its arrow.
 *
 * Asserted against source text, since nothing here renders.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const read = (p) => readFileSync(resolve(process.cwd(), 'src', p), 'utf8');
const picker = read('components/TagPicker.svelte');
const link = read('components/TagReorderLink.svelte');
const settings = read('components/PatchSettingsTags.svelte');
const creation = read('components/PatchFormAbout.svelte');

describe('TagPicker: reordering picked tags', () => {
  it('offers Reorder only when there is an order to change', () => {
    expect(picker).toMatch(/moving = \$derived\(reordering && selected\.length > 1\)/);
    expect(link).toMatch(/\{#if count > 1\}\s*<button[\s\S]{0,200}\{on \? 'Done' : 'Reorder'\}/);
    // Dropping to one tag ends the mode, so adding a second does not start it again.
    expect(picker).toMatch(/if \(reordering && selected\.length < 2\) reordering = false;/);
  });

  it('is switched from a text link in the Tags heading, on settings and at creation', () => {
    expect(picker).toContain('reordering = $bindable(false)');
    expect(picker).not.toContain("'Reorder'");
    expect(link).toContain('class="lt-btn-link"');
    for (const page of [settings, creation]) {
      expect(page).toMatch(/<TagReorderLink bind:on=\{reorderingTags\} count=\{tags\.length\}/);
      expect(page).toMatch(/<TagPicker[\s\S]{0,120}bind:reordering=\{reorderingTags\}/);
    }
    expect(settings).toMatch(/links-header-row">\s*<span class="links-label">Tags<\/span>\s*<TagReorderLink/);
  });

  it('swaps two neighbours and never moves a tag off either end', () => {
    expect(picker).toMatch(/if \(disabled \|\| to < 0 \|\| to >= selected\.length\) return;/);
    expect(picker).toContain('[next[i], next[to]] = [next[to], next[i]];');
  });

  it('gives each arrow half of the chip', () => {
    expect(picker).toMatch(/\.chip-half \{[^}]*position: absolute;[^}]*width: 50%;/);
    expect(picker).toMatch(/\.chip-half-earlier \{[^}]*left: 0;/);
    expect(picker).toMatch(/\.chip-half-later \{[^}]*right: 0;/);
    // The name is drawn over the two halves and must let the tap through.
    expect(picker).toMatch(/\.chip-moving \.chip-name \{[^}]*pointer-events: none;/);
  });

  it('names each arrow for a screen reader and stops at the ends', () => {
    expect(picker).toContain('aria-label="Move {name} earlier"');
    expect(picker).toContain('aria-label="Move {name} later"');
    expect(picker).toContain('disabled={disabled || i === 0}');
    expect(picker).toContain('disabled={disabled || i === selected.length - 1}');
  });

  it('shows the arrows in place of the remove mark, never beside it', () => {
    expect(picker).toMatch(/chip-half-later[\s\S]{0,300}\{:else\}\s*<button[\s\S]{0,80}lt-chip-remove/);
  });

  // The finder's merge dropped remove() while the mark still called it, so
  // the mark threw and a picked tag could not be taken off.
  it('still has the function its remove mark calls', () => {
    expect(picker).toContain('onclick={() => remove(name)}');
    expect(picker).toMatch(/function remove\(name\) \{/);
  });
});
