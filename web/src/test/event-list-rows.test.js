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

describe('a row says it repeats (issue #578)', () => {
  it('words the two frequencies, with the interval only when it is not 1', async () => {
    const { repeatsLabel } = await import('../lib/repeat.js');
    expect(repeatsLabel({ freq: 'weekly', interval: 1 })).toBe('Repeats weekly');
    expect(repeatsLabel({ freq: 'weekly', interval: 2 })).toBe('Repeats every 2 weeks');
    expect(repeatsLabel({ freq: 'monthly', interval: 1 })).toBe('Repeats monthly');
    expect(repeatsLabel({ freq: 'monthly', interval: 3 })).toBe('Repeats every 3 months');
    expect(repeatsLabel({ freq: 'weekly' })).toBe('Repeats weekly');
  });

  it('says nothing for a row that carries no rule, and never guesses', async () => {
    const { repeatsLabel } = await import('../lib/repeat.js');
    expect(repeatsLabel(undefined)).toBe('');
    expect(repeatsLabel(null)).toBe('');
    expect(repeatsLabel({})).toBe('');
    expect(repeatsLabel({ freq: 'daily', interval: 1 })).toBe('');
  });

  const facts = read('components/EventRowFacts.svelte');

  it('reads only the field the list sends, never the retired recurrence word or a source', () => {
    expect(facts).toContain('repeatsLabel(event?.repeats)');
    expect(markup(facts)).not.toMatch(/recurrence|source_id|rrule/i);
    expect(facts.replace(/\/\/.*$/gm, '')).not.toMatch(/event\??\.recurrence/);
  });

  it('is drawn by every surface that lists event rows', () => {
    for (const file of [
      'pages/EventsPage.svelte',
      'pages/PatchEvents.svelte',
      'pages/Dashboard.svelte',
      'pages/RemotePatch.svelte',
      'components/PatchProfileGlimpses.svelte',
    ]) {
      expect(markup(read(file)), file).toMatch(/<EventRowFacts (\{event\}|event=\{ev\}) \/>/);
    }
  });
});
