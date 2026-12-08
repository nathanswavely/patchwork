/**
 * The History tab says what each revision changed, not only that one happened.
 * Each revision row holds the text from before its edit, so a revision's
 * "after" is the next row, or the live proposal for the last one.
 *
 * Source-text assertions: there is no Svelte render library in this project.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('RevisionHistory: what changed', () => {
  const src = source('components/RevisionHistory.svelte');

  it('offers a native details element summarised "What changed"', () => {
    expect(src).toMatch(/<details[^>]*>/);
    expect(src).toMatch(/<summary>What changed<\/summary>/);
  });

  it('pairs a revision with the next one, or the current text for the last', () => {
    expect(src).toMatch(/function afterOf\(i\)/);
    expect(src).toMatch(/revisions\[i \+ 1\]/);
    expect(src).toMatch(/: \{ title, body, proposed: proposedBody \|\| '' \}/);
    expect(src).toMatch(/\{#each revisions as rev, i \(rev\.id\)\}/);
  });

  it('shows the earlier title only when it differs', () => {
    expect(src).toMatch(/titleChanged = rev\.title !== after\.title/);
    expect(src).toMatch(/\{#if titleChanged\}[\s\S]*Title was: \{rev\.title\}/);
  });

  it('diffs the body Before against After', () => {
    expect(src).toMatch(/import DiffView from '\.\/DiffView\.svelte'/);
    expect(src).toMatch(/bodyChanged = rev\.body !== after\.body/);
    expect(src).toMatch(/<DiffView oldText=\{rev\.body\} newText=\{after\.body\} oldLabel="Before" newLabel="After" \/>/);
  });

  // The sentence used to appear whenever title and body were unchanged,
  // which is also true of a revision that changed nothing at all.
  it('says the document text changed only when it did', () => {
    expect(src).toMatch(/proposedChanged = \(rev\.proposed_body \|\| ''\) !== after\.proposed/);
    expect(src).toMatch(/\{#if proposedChanged\}\s*<p class="lt-muted">The proposed document text changed\.<\/p>\s*\{:else if !titleChanged && !bodyChanged\}\s*<p class="lt-muted">No change to the text\.<\/p>/);
  });

  it('writes no em dash between the label and the note', () => {
    expect(src).not.toContain('&mdash;');
    // The colon sits inside the label: as its own span it rendered after
    // the space between the two, "Revision 1 : note".
    expect(src).toContain("Revision {rev.revision_number}{rev.change_note ? ':' : ''}</span>");
  });

  it('reloads when the proposal is updated', () => {
    expect(src).toMatch(/updatedAt = ''/);
    expect(src).toMatch(/loading = revisions\.length === 0;/);
    expect(src).toMatch(/\$effect\(\(\) => \{\s*updatedAt;/);
  });
});

describe('ProposalDetail hands the history the live text', () => {
  const src = source('pages/ProposalDetail.svelte');

  it('passes title, body and updated_at', () => {
    expect(src).toMatch(/<RevisionHistory[^>]*title=\{proposal\.title\}/);
    expect(src).toMatch(/<RevisionHistory[^>]*body=\{proposal\.body\}/);
    expect(src).toMatch(/<RevisionHistory[^>]*proposedBody=\{proposal\.proposed_body \|\| ''\}/);
    expect(src).toMatch(/<RevisionHistory[^>]*updatedAt=\{proposal\.updated_at\}/);
  });
});
