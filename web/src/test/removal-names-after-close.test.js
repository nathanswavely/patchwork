/**
 * A removal vote shows names after it closes
 * (docs/adr/2026-12-07-a-removal-vote-shows-names-after-it-closes.md).
 *
 * While a removal is voting the server sends one entry per ballot with no
 * identity, and says why in `voter_names`. The page must replace the voters
 * toggle with a line saying so, and keep everything else the section shows.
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

describe('VoteSection: names withheld on a removal', () => {
  const src = source('components/VoteSection.svelte');

  it("takes a voterNames prop that defaults to 'shown'", () => {
    expect(src).toMatch(/voterNames = 'shown'/);
  });

  it('says why names are missing, in each case the server names', () => {
    expect(src).toContain('Names are shown when voting closes.');
    expect(src).toContain('This vote was withdrawn, so names are not shown.');
    expect(src).toContain("Names on this vote are shown to the patch's members.");
    expect(src).toContain("You won't see names on a vote about you.");
  });

  it('replaces the toggle with the line rather than adding to it', () => {
    expect(src).toMatch(
      /\{#if voterNames === 'after_close'\}[\s\S]*?'withdrawn'[\s\S]*?'room_only'[\s\S]*?\{:else if voterNames === 'never'\}[\s\S]*?\{:else if voters\.length > 0\}[\s\S]*?toggle-voters/,
    );
  });

  it('keeps the counts bar, own ballot and quorum line outside that branch', () => {
    expect(src).toMatch(/approvePercent/);
    expect(src).toMatch(/quorum/i);
    const before = src.slice(0, src.indexOf("{#if voterNames === 'after_close'}"));
    expect(before).toMatch(/vote-bar/);
  });

  it('never names a voter from an identity the server blanked', () => {
    // The only place a voter's name is drawn is inside the list the
    // withheld branches skip.
    const names = src.match(/voter\.display_name/g) || [];
    expect(names.length).toBe(1);
  });
});

describe('ProposalDetail: passes the server answer through', () => {
  const src = source('pages/ProposalDetail.svelte');

  it("hands voter_names to VoteSection, 'shown' when absent", () => {
    expect(src).toMatch(/voterNames=\{proposal\.voter_names \|\| 'shown'\}/);
  });

  it('still reads a direct change from the dates, not from the voters list', () => {
    const block = src.slice(src.indexOf('let isDirectChange'), src.indexOf('let advisory'));
    expect(block).not.toMatch(/voters/);
    expect(block).toMatch(/applied_at === proposal\.created_at/);
  });
});
