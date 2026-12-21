/**
 * What an event row says in a list. Asserted against source text, since
 * this project has no Svelte render library.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { eventFormSource } from './event-form-source.js';

const read = (p) => readFileSync(resolve(__dirname, '..', p), 'utf8');
/** The markup alone: no script, no style, no comments. */
const markup = (src) =>
  src
    .replace(/<script[\s\S]*?<\/script>/g, '')
    .replace(/<style[\s\S]*?<\/style>/g, '')
    .replace(/<!--[\s\S]*?-->/g, '');

const eventsPage = read('pages/EventsPage.svelte') + read('components/EventListRow.svelte');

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

describe('a row names its co-hosts on the patch line', () => {
  const row = read('components/EventListRow.svelte');

  it('reads the field the list sends and names two, with a count for the rest', () => {
    expect(row).toContain('event.co_hosts');
    expect(row).toContain('const NAMED_CO_HOSTS = 2;');
    expect(markup(row)).toContain('+{moreCoHosts}');
  });

  it('keeps the hosts to one line', () => {
    expect(row).toMatch(/\.event-hosts \{[^}]*white-space: nowrap;/);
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
      'components/EventListRow.svelte',
      'pages/PatchEvents.svelte',
      'pages/Dashboard.svelte',
      'pages/RemotePatch.svelte',
      'components/PatchProfileGlimpses.svelte',
    ]) {
      expect(markup(read(file)), file).toMatch(/<EventRowFacts (\{event\}|event=\{ev\}) \/>/);
    }
  });
});

describe('an event may say it is a paid one (issue #580)', () => {
  it('words the one answer and says nothing for anything else', async () => {
    const { admissionLabel } = await import('../lib/admission.js');
    expect(admissionLabel('paid')).toBe('Paid');
    // Unsaid never reads as free, and there is no "free" to say.
    for (const unsaid of [null, undefined, '', 'free', 'donation', 0]) {
      expect(admissionLabel(unsaid)).toBe('');
    }
  });

  it('sends what one "Paid event" checkbox says', async () => {
    const { admissionField } = await import('../lib/admission.js');
    expect(admissionField(true)).toBe('paid');
    // Unticked is null, never undefined: a key left out of a PATCH is a
    // stored answer kept, and this is how "paid" is taken back.
    expect(admissionField(false)).toBeNull();
    expect(admissionField(undefined)).toBeNull();
  });

  const facts = read('components/EventRowFacts.svelte');

  it('is never on a list row: the event page is where it is said', () => {
    expect(facts.replace(/\/\/.*$/gm, '')).not.toMatch(/admission|Paid/);
    expect(read('components/PatchProfileGlimpses.svelte')).not.toContain('event.admission');
  });

  const detail = read('pages/EventDetail.svelte');

  it('sits beside the event link on the event page, with or without one', () => {
    const row = markup(detail).match(/\{#if eventLinkHost \|\| admission\}[\s\S]*?Tickets &amp; details[\s\S]*?<\/div>/);
    expect(row).not.toBeNull();
    expect(row[0]).toContain('<span class="admission">{admission}</span>');
    // The separator is an expression: Svelte trims literal whitespace at
    // the head of an {#if} body.
    expect(row[0]).toContain("{#if admission && eventLinkHost}<span aria-hidden=\"true\">{'·'}</span>{/if}");
    expect(detail).toContain('admissionLabel(event?.admission)');
  });

  const form = eventFormSource();

  it('is one optional "Paid event" checkbox on the form, and round-trips through an edit', () => {
    const box = markup(form).match(/<label class="lt-check">\s*<input type="checkbox" bind:checked=\{paidEvent\}[^>]*\/>\s*<span>Paid event<\/span>\s*<\/label>/);
    expect(box).not.toBeNull();
    expect(box[0]).not.toMatch(/required/);
    // Not a three-way question, and no amount is asked for anywhere.
    expect(markup(form)).not.toMatch(/Is it free|Not saying/);
    // Loaded from the event being edited, a co-host's included: the form
    // has one load path for every editor.
    expect(form).toContain("paidEvent = event.admission === 'paid';");
    // And always sent back, so an unrelated edit cannot reset it.
    expect(form).toContain('admission: imported ? undefined : admissionField(paidEvent),');
    // Nothing on the form, a row or the event page says "Free".
    for (const file of ['pages/EventForm.svelte', 'components/EventRowFacts.svelte', 'lib/admission.js']) {
      expect(read(file), file).not.toMatch(/['">]Free['"<]/);
    }
  });
});
