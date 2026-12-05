/**
 * Credit is for adding, never for owning
 * (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md).
 *
 * No Svelte render library here, so the wiring is asserted against source
 * text: where "Added by" may appear, that no profile surface prints a count,
 * and which controls send which field.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const source = (rel) => readFileSync(resolve(process.cwd(), 'src', rel), 'utf8');

describe('adder credit', () => {
  it('the patch page names the adder only while the patch is unclaimed', () => {
    const src = source('components/PatchProfileHead.svelte');
    expect(src).toMatch(/let addedBy = \$derived\(isUnclaimed \? /);
    expect(src).toMatch(/addedBy: data\.added_by \|\| null/);
    expect(src).toMatch(/\{#if addedBy\}/);
    expect(src).toMatch(/Added by <a href="\/users\/\{addedBy\.username\}"/);
    // Said once, and only through the guarded value.
    expect(src.match(/Added by/g)).toHaveLength(1);
  });

  it('the profile lists what was added and never counts it', () => {
    const src = source('pages/UserProfile.svelte');
    expect(src).toMatch(/Brought to the quilt/);
    expect(src).toMatch(/profile\?\.added_patches/);
    expect(src).toMatch(/\{#if addedPatches\.length > 0\}/);
    expect(src).toMatch(/Show all/);
    // No expression prints the list's length: it only gates and folds.
    // The length only ever appears inside {#if ...} or the fold's comparison.
    expect(src).not.toMatch(/\{addedPatches\.length\}/);
    const section = src.slice(src.indexOf('Brought to the quilt'), src.indexOf('Brought to the quilt') + 900);
    expect(section).not.toMatch(/\{addedPatches\.length\}/);
    expect(section).not.toMatch(/added_count/);
  });

  it('Account settings sends credit_added_patches', () => {
    const src = source('pages/AccountSettings.svelte');
    expect(src).toMatch(/creditAdded = !!me\.credit_added_patches/);
    expect(src).toMatch(/body: \{ credit_added_patches: value \}/);
  });

  it('the suggestion form writes the same setting only when it changed', () => {
    const src = source('pages/SubmitPatch.svelte');
    expect(src).toMatch(/if \(creditAdded !== creditStored\)/);
    expect(src).toMatch(/body: \{ credit_added_patches: creditAdded \}/);
  });

  it('Patch Settings sends added_by_hidden from its own control only', () => {
    const info = source('pages/PatchSettingsInfo.svelte');
    expect(info).toMatch(/body: \{ added_by_hidden: value \}/);
    expect(info).toMatch(/\{#if addedBy\}/);
    expect(info.match(/body: \{ added_by_hidden/g)).toHaveLength(1);
    const shell = source('components/PatchShell.svelte');
    expect(shell).toMatch(/addedBy = data\.added_by \|\| null/);
    expect(shell).toMatch(/addedByHidden = data\.added_by_hidden === true/);
  });

  it('the review queue links the record and grants nothing', () => {
    const src = source('pages/AdminSubmissions.svelte');
    expect(src).toMatch(/submitter_added_count > 0/);
    expect(src).toMatch(/submitter_trusted/);
  });
});

describe('the unclaimed notice is a state line and a row of actions', () => {
  const src = source('components/PatchProfileHead.svelte');
  const state = src.slice(src.indexOf('<p class="state-notice">'), src.indexOf('<p class="state-actions">'));
  const actions = src.slice(src.indexOf('<p class="state-actions">'), src.indexOf('<TellTheOwner'));

  it('says who added it once, and keeps the way to About either way', () => {
    expect(state).toMatch(/\{#if addedBy\}[\s\S]*from the community[\s\S]*\{:else\}[\s\S]*The community added it/);
    expect(state.match(/class="provenance-link"/g)).toHaveLength(2);
  });

  it('holds no action in the state line', () => {
    expect(state).not.toContain('/claim');
    expect(state).not.toContain('tellOwnerOpen');
  });

  it('offers claiming and telling the owner as quiet buttons, never a primary one', () => {
    expect(actions).toContain("It's mine");
    expect(actions).toContain('I know whose it is');
    expect(actions).not.toContain('lt-btn-primary');
  });
});
