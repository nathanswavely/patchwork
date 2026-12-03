/**
 * A vote everyone answered the same way is decided
 * (docs/adr/2026-12-03-a-vote-everyone-answered-the-same-way-is-decided.md).
 *
 * The last ballot closes the vote, and after it there is nothing left to
 * change, so the page has to say so before the click. Which ballots would
 * close it is the server's answer (`closing_ballots`), computed by the rule
 * the close runs; the page renders it rather than redoing the arithmetic.
 *
 * Source-text assertions, as everywhere in this suite: there is no Svelte
 * render library here.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('VoteSection: the early close is said where people vote', () => {
  const src = source('components/VoteSection.svelte');

  it('takes both answers from the server', () => {
    expect(src).toMatch(/closesOnTurnout = false/);
    expect(src).toMatch(/closingBallots = \[\]/);
  });

  it('warns before the ballot that would close the vote, never after', () => {
    expect(src).toMatch(/closes and can't be changed after/);
    expect(src).toMatch(/windowClosed \|\| advisory/);
  });

  it('states the rule only where it runs and there is more than one voter', () => {
    expect(src).toMatch(/closesOnTurnout && !advisory && !windowClosed && electorateSize > 1 && !closingWarning/);
    expect(src).toMatch(/unless some approved and some rejected/);
  });
});

describe('ProposalDetail: the warning is not bypassed', () => {
  const src = source('pages/ProposalDetail.svelte');

  it('passes the server fields through', () => {
    expect(src).toMatch(/closesOnTurnout=\{proposal\.closes_on_turnout === true\}/);
    expect(src).toMatch(/closingBallots=\{proposal\.closing_ballots \|\| \[\]\}/);
  });

  // The sticky bar appears only once the panel has scrolled away, and the
  // panel is where the warning is.
  it('keeps the sticky bar off for the voter whose ballot would close it', () => {
    const guard = src.split('\n').find((l) => l.includes('{#if proposal') && l.includes('activeTab'));
    expect(guard).toMatch(/!\(proposal\.closing_ballots\?\.length > 0\)/);
  });
});
