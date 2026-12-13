/**
 * Outcome notes: what happens next, appended to a settled proposal.
 *
 * The server decides who may add (can_add_outcome) and who may withdraw
 * (can_strike); the page only draws what it is told. A note is never edited:
 * a withdrawn one shows a line saying so and no body.
 *
 * There is no Svelte render library in this project, so component wiring is
 * asserted against source text.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('ProposalDetail: where the section appears', () => {
  const src = source('pages/ProposalDetail.svelte');

  it('only on a settled proposal, never an election or a removal', () => {
    expect(src).toMatch(/proposal\.status === 'approved' \|\| proposal\.status === 'rejected'/);
    expect(src).toMatch(/!isElection && !proposal\.removal/);
  });

  it('only when there is a note to read or the server says the viewer may write one', () => {
    expect(src).toMatch(/\(proposal\.outcomes\?\.length \?\? 0\) > 0 \|\| proposal\.can_add_outcome === true/);
  });

  it('is headed "What happens next" and refetches without blanking the page', () => {
    expect(src).toMatch(/<h2>What happens next<\/h2>/);
    expect(src).toMatch(/onChanged=\{refreshAfterVote\}/);
  });
});

describe('ProposalOutcomes', () => {
  const src = source('components/ProposalOutcomes.svelte');

  it('posts a note and a withdrawal to the outcome routes, and never edits', () => {
    expect(src).toMatch(/api\(`proposals\/\$\{proposalId\}\/outcomes`,\s*\{\s*method:\s*'POST'/);
    expect(src).toMatch(/api\(`proposals\/\$\{proposalId\}\/outcomes\/\$\{id\}\/strike`,\s*\{\s*method:\s*'POST'/);
    expect(src).not.toMatch(/method:\s*'(PATCH|PUT|DELETE)'/);
  });

  it('words a withdrawn note by whose hand withdrew it', () => {
    expect(src).toMatch(/\{#if o\.struck_by_author\}\s*\{o\.author_name\} withdrew a note on \{formatDay\(o\.struck_at\)\}\./);
    expect(src).toMatch(/\{o\.struck_by_name\} withdrew a note by \{o\.author_name\} on \{formatDay\(o\.struck_at\)\}\./);
  });

  it('offers the words of a withdrawn note only when the server sent some', () => {
    expect(src).toMatch(/\{#if o\.body\}\s*<details>\s*<summary>Show the note<\/summary>\s*<MarkdownRenderer content=\{o\.body\} \/>/);
    // The live note's body is rendered only in the else branch of struck.
    expect(src).toMatch(/\{:else\}\s*<div class="note">/);
  });

  it('renders a note in markdown with author, day and the review date', () => {
    expect(src).toMatch(/<MarkdownRenderer content=\{o\.body\}/);
    expect(src).toMatch(/\{o\.author_name\}\{' · '\}\{formatDay\(o\.created_at\)\}/);
    expect(src).toMatch(/\{#if o\.review_on\}\{' · '\}Review on \{formatDay\(o\.review_on\)\}\{\/if\}/);
  });

  it('offers withdrawal only where the server says can_strike, behind a confirm', () => {
    expect(src).toMatch(/\{#if o\.can_strike\}\s*<ConfirmAction\s+label="Withdraw this note"\s+confirmLabel="Withdraw"\s+variant="danger"/);
  });

  it('offers the form only where the server says canAdd, labelled by whether notes exist', () => {
    expect(src).toMatch(/\{#if canAdd\}/);
    // Not the section's own heading again: the form sits right under it.
    expect(src).toMatch(/\{hasLive \? 'Update' : 'Note'\}/);
    expect(src).toMatch(/outcomes\.some\(\(o\) => !o\.struck\)/);
    expect(src).toMatch(/Add note/);
  });

  it('has an optional review date floored at the browser local today and one honest hint', () => {
    expect(src).toMatch(/type="date" min=\{minDate\}/);
    expect(src).toMatch(/now\.getFullYear\(\)/);
    expect(src).not.toMatch(/toISOString/);
    expect(src).toMatch(/One reminder is sent on that day\./);
  });

  it('sends review_on only when one is set', () => {
    expect(src).toMatch(/if \(reviewOn\) payload\.review_on = reviewOn;/);
  });

  it('refuses an empty note before asking the server, and reports back through onChanged', () => {
    expect(src).toMatch(/if \(!body\.trim\(\)\) \{\s*error = 'Write what happens next\.';/);
    expect(src.match(/onChanged\(\)/g)?.length).toBe(2);
  });

  it('formats a date-only review day without shifting it across zones', () => {
    const dt = source('lib/datetime.js');
    expect(dt).toContain('const dateOnly = ');
    expect(dt).toContain('new Date(Number(y), Number(m) - 1, Number(d))');
  });
});

describe('GovernanceRecord: the latest note is labelled, not a summary', () => {
  const src = source('pages/GovernanceRecord.svelte');
  it('renders the note on its own muted line, led by its label', () => {
    expect(src).toMatch(/\{#if e\.note\}<p class="summary lt-muted">\{'Latest note: '\}\{e\.note\}<\/p>\{\/if\}/);
  });
});
