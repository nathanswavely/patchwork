/**
 * A proposal's text changes through a revision or not at all.
 *
 * PATCH /api/v1/proposals/{id} used to accept title and body with no status
 * check and no snapshot, so the question could change under votes already
 * cast and nothing recorded that it had. The revisions route kept the earlier
 * text and a change note, and no page called it. The form here is that
 * caller; the server now refuses the PATCH.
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

describe('ReviseProposal: the edit is a revision', () => {
  const src = source('components/ReviseProposal.svelte');

  it('posts to the revisions route and never PATCHes the proposal', () => {
    expect(src).toMatch(/api\(`proposals\/\$\{proposalId\}\/revisions`,\s*\{\s*method:\s*'POST'/);
    expect(src).not.toMatch(/method:\s*'PATCH'/);
  });

  it('always sends a change note, and refuses to save without one', () => {
    expect(src).toMatch(/change_note:\s*changeNote\.trim\(\)/);
    expect(src).toMatch(/if \(!payload\.change_note\)/);
  });

  it('sends only the fields that moved, and nothing when none did', () => {
    expect(src).toMatch(/if \(title\.trim\(\) !== currentTitle\) payload\.title/);
    expect(src).toMatch(/if \(body !== currentBody\) payload\.body/);
    expect(src).toMatch(/payload\.title === undefined && payload\.body === undefined/);
  });

  it('says ballots stay only where there are ballots', () => {
    expect(src).toMatch(/\{#if hasBallots\}\{' '\}Votes already cast stay as they are\.\{\/if\}/);
  });
});

describe('ProposalDetail: who is offered the edit', () => {
  const src = source('pages/ProposalDetail.svelte');

  it('offers it to the author of an open proposal, never on an election', () => {
    expect(src).toMatch(/canRevise = \$derived\(!!isAuthor && proposal\?\.status === 'open' && !proposal\?\.election_phase\)/);
    expect(src).toMatch(/\{#if canRevise && !revising\}/);
  });

  it('refetches the proposal once a revision is saved', () => {
    expect(src).toMatch(/onSaved=\{handleRevised\}/);
    expect(src).toMatch(/async function handleRevised\(\) \{\s*revising = false;\s*await refreshAfterVote\(\);/);
  });
});
