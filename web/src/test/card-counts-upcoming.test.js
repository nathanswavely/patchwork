/**
 * A patch card in the cards list states what is coming up, the figure the
 * profile it opens states (CONTEXT.md "Upcoming events"). It used to print
 * the tree's all-time event_count, so a patch idle since spring read as
 * busy. A remote patch's snapshot carries only event_count, and keeps the
 * plain word "events" for it: the two numbers never wear each other's word.
 *
 * Source text, as everything on the frontend is here; the rendered card was
 * read in a browser.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const home = () => readFileSync(resolve(process.cwd(), 'src', 'components/SocialHomeCardsPanel.svelte'), 'utf8');

function cardStats() {
  const m = home().match(/<p class="card-stats">[\s\S]*?<\/p>/);
  expect(m, 'card-stats line').toBeTruthy();
  return m[0];
}

describe('a patch card counts upcoming events', () => {
  it('prints upcoming_event_count, labelled upcoming', () => {
    expect(cardStats()).toMatch(/\{patch\.upcoming_event_count\} upcoming/);
  });

  it('falls back to the all-time count only where there is no upcoming one, and calls it events', () => {
    const s = cardStats();
    expect(s).toMatch(/patch\.upcoming_event_count !== undefined/);
    expect(s).toMatch(/\{:else\}\{patch\.event_count \|\| 0\} event/);
    expect(s).not.toMatch(/\{patch\.event_count[^}]*\}\s*upcoming/i);
  });
});
