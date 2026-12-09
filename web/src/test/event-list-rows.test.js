/**
 * What an event row says in a list. Asserted against source text, since
 * this project has no Svelte render library.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const read = (p) => readFileSync(resolve(__dirname, '..', p), 'utf8');
/** The markup alone: no script, no style, no comments. */
const markup = (src) =>
  src
    .replace(/<script[\s\S]*?<\/script>/g, '')
    .replace(/<style[\s\S]*?<\/style>/g, '')
    .replace(/<!--[\s\S]*?-->/g, '');

const eventsPage = read('pages/EventsPage.svelte');

describe('"Community-submitted" on event rows (issue #575)', () => {
  it('is not on a row of the events list', () => {
    expect(markup(eventsPage)).not.toContain('Community-submitted');
    expect(markup(eventsPage)).not.toMatch(/node_status === 'unclaimed'/);
  });

  it('is still said on the event page and on the patch', () => {
    expect(markup(read('pages/EventDetail.svelte'))).toContain('Community-submitted');
    expect(markup(read('components/PatchProfileGlimpses.svelte'))).toContain('Community-submitted');
    expect(markup(read('pages/PatchEvents.svelte'))).toContain('community-submitted');
  });
});
