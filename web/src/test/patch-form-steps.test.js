/**
 * Patch creation in four steps, with the block drafter on the Appearance
 * step. There is no Svelte render library here, so the wiring is asserted
 * against source text; the flow was walked in a browser at desktop and phone
 * widths, and web/e2e/patches.spec.js walks it in Playwright. The tile
 * choice itself is plain JavaScript and is tested by running it.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { appearanceFor, bundlePalette, paletteBundle, tileBlock, tilePalette } from '../lib/tileChoice.js';
import { PALETTES, PALETTE_KEYS } from '../lib/quiltTheme.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

const form = source('pages/PatchForm.svelte');
// Steps one and four are components of their own (PatchFormAbout,
// PatchFormGovernance): their branch in the form is the component tag.
const stepParts = {
  1: source('components/PatchFormAbout.svelte'),
  4: source('components/PatchFormGovernance.svelte'),
};

/** The markup of one step's branch, from its {#if}/{:else if} to the next. */
function stepBranch(n) {
  if (stepParts[n]) return stepParts[n];
  const opens = {
    1: '{#if step === 1}',
    2: '{:else if step === 2}',
    3: '{:else if step === 3}',
    4: '{:else}\n',
  };
  const closes = { 1: '{:else if step === 2}', 2: '{:else if step === 3}', 3: '{:else}\n', 4: '{/if}\n\n        {#if error}' };
  const start = form.indexOf(opens[n], form.indexOf('{#if step === 1}'));
  const end = form.indexOf(closes[n], start + opens[n].length);
  expect(start, `step ${n} branch`).toBeGreaterThan(-1);
  expect(end, `step ${n} branch end`).toBeGreaterThan(start);
  return form.slice(start, end);
}

describe('the four steps', () => {
  it('names them in order', () => {
    expect(form).toContain(`const STEPS = ['About', 'Where', 'Appearance', "How it's run"];`);
  });

  it("draws them with Liquid Textile's steps, a passed step a link back", () => {
    expect(form).toContain('<ol class="lt-steps">');
    expect(form).toMatch(/\{#if i \+ 1 < step\}\s*<a class="lt-step"/);
    expect(form).toContain(`aria-current={i + 1 === step ? 'step' : undefined}`);
    // The component the markup relies on is vendored, not written here.
    expect(source('vendor/liquid-textile/foundation.css')).toContain('.lt-steps {');
  });

  it('puts each field on its step', () => {
    const about = stepBranch(1);
    for (const id of ['id="name"', 'id="description"', 'AIUseQuestion', 'id="website"', 'TagPicker', 'nonprofit', 'AIWorkQuestion', 'id="setup-slug"']) {
      expect(about, id).toContain(id);
    }
    const where = stepBranch(2);
    for (const id of ['id="address"', 'MapLocationPicker', 'id="patch-timezone"']) {
      expect(where, id).toContain(id);
    }
    expect(stepBranch(3)).toContain('<TileChooser bind:tile disabled={submitting} />');
    const run = stepBranch(4);
    for (const id of ['name="template"', 'name="membership_policy"', 'Members and governance', 'The lining']) {
      expect(run, id).toContain(id);
    }
  });

  it('asks for the template before the policy it seeds', () => {
    const run = stepBranch(4);
    expect(run.indexOf('name="template"')).toBeLessThan(run.indexOf('name="membership_policy"'));
  });

  it('keeps the create-only intro to the first step', () => {
    expect(form).toMatch(/<h1>Create Patch<\/h1>\s*\{#if step === 1\}\s*<p class="lt-muted"[^>]*>Start a new community/);
  });
});

describe('steps live in the browser history', () => {
  it('reads the step from the address and never past the furthest reached', () => {
    expect(form).toMatch(/getQuery\(\)\.get\('step'\)/);
    expect(form).toMatch(/Math\.min\(Math\.max\(n, 1\), reached\)/);
  });

  it('corrects an address naming a step this visit never reached', () => {
    expect(form).toMatch(/replaceRoute\(`\$\{getPath\(\)\}\?step=\$\{step\}`\)/);
  });

  it('pushes each step, so the back gesture is a step and not the page', () => {
    expect(form).toMatch(/navigate\(`\$\{getPath\(\)\}\?step=\$\{n\}`, \{ force: true \}\)/);
  });

  it('makes Back and the back gesture the same move', () => {
    expect(form).toContain('patchStepFrom: from');
    expect(form).toMatch(/if \(window\.history\.state\?\.patchStepFrom === step - 1\) \{\s*window\.history\.back\(\);/);
  });

  it('hands focus to the new step heading', () => {
    expect(form).toContain('<h2 class="step-title" tabindex="-1" bind:this={stepHeading}>');
    expect(form).toMatch(/await tick\(\);\s*stepHeading\?\.focus\(\);/);
  });
});

describe('each step is checked on Next, and all of them again on Create', () => {
  it('checks a step before leaving it', () => {
    expect(form).toMatch(/async function next\(\) \{\s*const problem = checkStep\(step\);/);
    expect(form).toMatch(/if \(n === 1\) \{\s*if \(!name\.trim\(\)\) return 'Name is required';/);
    expect(form).toMatch(/if \(n === 2 && mode !== 'setup' && chosenZone && !isPlaceZone\(chosenZone\)\)/);
  });

  it('returns to the step holding a problem found at Create', () => {
    expect(form).toMatch(/for \(let n = 1; n <= STEPS\.length; n\+\+\) \{\s*const problem = checkStep\(n\);\s*if \(problem\) \{\s*if \(n !== step\) await go\(n\);/);
  });

  it('sends Enter to Next until the last step', () => {
    expect(form).toMatch(/if \(step < STEPS\.length\) next\(\);\s*else handleSubmit\(\);/);
  });
});

describe('one request at the end', () => {
  it('creates the patch with one POST carrying the chosen appearance', () => {
    expect(form.match(/api\('nodes', \{ method: 'POST'/g)?.length).toBe(1);
    expect(form).toContain('const appearance = appearanceFor(tile);');
    expect(source('lib/patchFormSeed.js')).toMatch(/template,\s*timezone: chosenZone \|\| undefined,\s*appearance,/);
  });
});

describe('on a phone', () => {
  it('rides Back and Next in the action bar, with the tile on the Appearance step', () => {
    expect(form).toContain(`<div class={isNarrow() ? 'lt-action-bar step-bar' : 'step-actions'}>`);
    expect(form).toMatch(/\{#if step === 3 && isNarrow\(\)\}\s*<span class="bar-tile">\s*<TilePreview/);
  });
});

describe('the Appearance step', () => {
  const chooser = source('components/TileChooser.svelte');

  it('offers a preset or a block of your own, the preset first', () => {
    expect(chooser).toMatch(/\{ value: 'preset', label: 'Use a preset' \},\s*\{ value: 'draft', label: 'Design your own' \}/);
  });

  it('drafts in the same drafter Patch Settings uses', () => {
    expect(chooser).toContain('<BlockDrafter bind:draft={tile.draftBlock} bind:bundle={tile.bundle} />');
    expect(source('pages/PatchSettingsAppearance.svelte')).toContain('<BlockDrafter');
  });

  it('starts a drafted block in the fabrics of the preset on screen', () => {
    expect(chooser).toMatch(/if \(mode === 'draft' && !tile\.bundle\.length\) tile\.bundle = paletteBundle\(tile\.palette\);/);
  });

  it('starts creation on a random preset and setup on what the listing wears', () => {
    const seed = source('lib/patchFormSeed.js');
    expect(seed).toMatch(/mode: 'preset',\s*palette: PALETTE_KEYS\[Math\.floor\(Math\.random\(\)/);
    expect(seed).toMatch(/mode: drafted \? 'draft' : 'preset'/);
  });
});

describe('tile choice', () => {
  const draftBlock = { grid: 2, seams: [[0, 0, 8, 8]], colors: { '0,0': [0, 1] } };
  const base = {
    palette: PALETTE_KEYS[0],
    block: 'pinwheel',
    draftBlock,
    bundle: ['#112233', '#445566', '#778899'],
    rotation: 90,
    icon: '',
  };

  it('saves a preset as a palette and a block key', () => {
    expect(appearanceFor({ ...base, mode: 'preset' })).toEqual({ rotation: 90, palette: PALETTE_KEYS[0], block: 'pinwheel' });
  });

  it('saves a drafted block inline with its bundle, and nothing of the preset', () => {
    const a = appearanceFor({ ...base, mode: 'draft' });
    expect(a).toEqual({ rotation: 90, block: draftBlock, bundle: base.bundle });
    expect(a).not.toHaveProperty('palette');
    // A copy, so editing after the request cannot change what was sent.
    expect(a.block).not.toBe(draftBlock);
  });

  it('sends a motif only when one is chosen', () => {
    expect(appearanceFor({ ...base, mode: 'preset', icon: 'music' }).icon).toBe('music');
    expect(appearanceFor({ ...base, mode: 'preset' })).not.toHaveProperty('icon');
  });

  it('previews the selected mode', () => {
    expect(tileBlock({ ...base, mode: 'draft' })).toBe(draftBlock);
    expect(tileBlock({ ...base, mode: 'preset' })).toBe('pinwheel');
    expect(tilePalette({ ...base, mode: 'draft' }).slots).toEqual(base.bundle);
    expect(tilePalette({ ...base, mode: 'preset' }).primary).toBe(PALETTES[PALETTE_KEYS[0]].primary);
  });

  it('gives a one-fabric bundle a ground', () => {
    const p = bundlePalette(['#cc3300']);
    expect(p.secondary).toBe('#cc3300');
    expect(p.bg).not.toBe('#cc3300');
  });

  it('turns a palette into the bundle a draft starts from', () => {
    const p = PALETTES[PALETTE_KEYS[0]];
    expect(paletteBundle(PALETTE_KEYS[0])).toEqual([p.primary, p.secondary, p.bg]);
  });
});

describe('controls that now sit inside a form', () => {
  // A <button> with no type submits its form. The fabric wall and the map
  // picker were built for pages with no form around them; inside the steps
  // a fabric pick moved to the last step, and the map's confirm could submit.
  for (const file of ['components/BundlePicker.svelte', 'components/MapLocationPicker.svelte', 'components/TileChooser.svelte']) {
    it(`${file} gives every button a type`, () => {
      const buttons = source(file).match(/<button\b[^>]*>/g) || [];
      expect(buttons.length).toBeGreaterThan(0);
      for (const b of buttons) expect(b, b).toMatch(/type="button"/);
    });
  }
});

describe('one drawing of a tile', () => {
  it('is TilePreview, on every page that shows one', () => {
    for (const file of ['pages/PatchForm.svelte', 'components/TileChooser.svelte', 'pages/PatchSettingsAppearance.svelte', 'components/QuiltIconSettings.svelte']) {
      const src = source(file);
      expect(src, file).toContain("import TilePreview from");
      expect(src, file).not.toMatch(/import \* as d3 from 'd3'/);
    }
  });
});
