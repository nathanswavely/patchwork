/**
 * A tie for the last seat is broken by who stood first, and the panel says so
 * (the server names the tied candidates as `election_tie`).
 *
 * Source-text assertions: there is no Svelte render library in this project.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const src = readFileSync(resolve(process.cwd(), 'src/components/ElectionPanel.svelte'), 'utf8');

describe('ElectionPanel: a tie for the last seat', () => {
  it('reads the tied names from the proposal payload', () => {
    expect(src).toMatch(/proposal\?\.election_tie/);
  });

  // After the close the page names who was seated, and the live tally can
  // have moved since, so a tie read then could point at the wrong person.
  it('speaks only while voting is open', () => {
    expect(src).toMatch(/tieNames = \$derived\(phase === 'voting' \? proposal\?\.election_tie \|\| \[\] : \[\]\)/);
  });

  it('says who is level and that the earlier candidate takes the seat', () => {
    expect(src).toContain('have the same number of approvals for the last seat. If that holds when voting closes, the seat goes to whoever stood first.');
    expect(src).toMatch(/\{#if tieList\}/);
  });
});
