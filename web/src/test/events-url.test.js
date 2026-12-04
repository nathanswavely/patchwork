/**
 * The events page's view in its URL (#507): `/events?when=weekend&tags=x`
 * is a link somebody can post. The parse and serialize halves are pure and
 * tested as such; the page's wiring is asserted against source text, since
 * this project has no Svelte render library.
 */
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import {
  parseEventsQuery,
  eventsQueryString,
  hasEventsParams,
  WHEN_PRESETS,
} from '../lib/eventsUrl.js';

const parse = (qs) => parseEventsQuery(new URLSearchParams(qs));

describe('parseEventsQuery', () => {
  it('reads the default view from an empty query', () => {
    expect(parse('')).toEqual({ datePreset: 'any', customFrom: '', customTo: '', tags: [], q: '' });
  });

  it('reads every relative preset by name', () => {
    for (const when of WHEN_PRESETS) {
      expect(parse(`when=${when}`).datePreset).toBe(when);
    }
  });

  it('falls back to any date for a when it does not know', () => {
    expect(parse('when=yesterday').datePreset).toBe('any');
    expect(parse('when=custom').datePreset).toBe('any');
  });

  it('reads a custom range as dates', () => {
    expect(parse('from=2026-12-10&to=2026-12-12')).toMatchObject({
      datePreset: 'custom',
      customFrom: '2026-12-10',
      customTo: '2026-12-12',
    });
    expect(parse('from=2026-12-10')).toMatchObject({ datePreset: 'custom', customFrom: '2026-12-10', customTo: '' });
  });

  it('puts a backwards range the right way round', () => {
    expect(parse('from=2026-12-12&to=2026-12-10')).toMatchObject({
      customFrom: '2026-12-10',
      customTo: '2026-12-12',
    });
  });

  it('drops dates it cannot read', () => {
    expect(parse('from=next-friday').datePreset).toBe('any');
    expect(parse('from=2026-02-30').datePreset).toBe('any');
    expect(parse('to=2026-12-12').datePreset).toBe('any');
    expect(parse('from=2026-12-10&to=soon')).toMatchObject({ customFrom: '2026-12-10', customTo: '' });
  });

  it('lets a preset win over dates when a link carries both', () => {
    expect(parse('when=today&from=2026-12-10')).toMatchObject({ datePreset: 'today', customFrom: '' });
  });

  it('reads tags as a comma list, trimmed, lowercased and without repeats', () => {
    expect(parse('tags=live-music,Folk,,live-music, jazz').tags).toEqual(['live-music', 'folk', 'jazz']);
  });

  it('reads the search text', () => {
    expect(parse('q=%20open%20mic%20').q).toBe('open mic');
  });
});

describe('eventsQueryString', () => {
  it('writes nothing for the default view', () => {
    expect(eventsQueryString({})).toBe('');
    expect(eventsQueryString({ datePreset: 'any', tags: [], q: '  ' })).toBe('');
  });

  it('writes a preset as its name, never as dates', () => {
    expect(eventsQueryString({ datePreset: 'today' })).toBe('when=today');
    expect(eventsQueryString({ datePreset: 'weekend', customFrom: '2026-12-10' })).toBe('when=weekend');
  });

  it('writes a custom range as from and to', () => {
    expect(eventsQueryString({ datePreset: 'custom', customFrom: '2026-12-10', customTo: '2026-12-12' }))
      .toBe('from=2026-12-10&to=2026-12-12');
    expect(eventsQueryString({ datePreset: 'custom', customFrom: '2026-12-10' })).toBe('from=2026-12-10');
    expect(eventsQueryString({ datePreset: 'custom' })).toBe('');
  });

  it('writes tags as a readable comma list', () => {
    expect(eventsQueryString({ datePreset: 'weekend', tags: ['live-music', 'folk'] }))
      .toBe('when=weekend&tags=live-music,folk');
  });

  it('escapes the search text', () => {
    expect(eventsQueryString({ q: 'open mic & more' })).toBe('q=open+mic+%26+more');
  });

  it('round-trips every view it writes', () => {
    const views = [
      { datePreset: 'any', customFrom: '', customTo: '', tags: [], q: '' },
      { datePreset: 'nextweek', customFrom: '', customTo: '', tags: ['live-music'], q: '' },
      { datePreset: 'custom', customFrom: '2026-12-10', customTo: '2026-12-31', tags: ['folk', 'jazz'], q: 'open mic' },
      { datePreset: 'month', customFrom: '', customTo: '', tags: ['música'], q: 'a,b' },
    ];
    for (const view of views) {
      expect(parse(eventsQueryString(view))).toEqual(view);
    }
  });
});

describe('hasEventsParams', () => {
  it('tells a link that names a view from a bare one', () => {
    expect(hasEventsParams(new URLSearchParams(''))).toBe(false);
    expect(hasEventsParams(new URLSearchParams('registry=https://x.example'))).toBe(false);
    expect(hasEventsParams(new URLSearchParams('tags='))).toBe(true);
    expect(hasEventsParams(new URLSearchParams('when=today'))).toBe(true);
  });
});

describe('the events page keeps its view in the URL', () => {
  const src = readFileSync(resolve(process.cwd(), 'src/pages/EventsPage.svelte'), 'utf8');

  it('reads the view from the URL on arrival', () => {
    expect(src).toContain('parseEventsQuery(query)');
    expect(src).toContain('if (hasEventsParams(query))');
  });

  it('writes it with replaceState, not a history entry per change', () => {
    expect(src).toContain('replaceRoute(want)');
    expect(src).not.toMatch(/navigate\(`\$\{path\}\?/);
  });

  it('writes onto the scoped path, so a scope switch keeps the view', () => {
    expect(src).toContain("scopedPath('events', quiltScope)");
  });

  it('walks every page while the browser-side filter is on', () => {
    // The tag and search filter runs over the loaded rows, so over page one
    // it could only find page one's matches.
    expect(src).toContain("events = await allPages('events', query)");
    expect(src).toMatch(/if \(filterActive\) \{/);
  });

  it('does not move the range while the custom dates are being typed', () => {
    expect(src).toContain('bind:value={draftFrom}');
    expect(src).toContain('bind:value={draftTo}');
    expect(src).not.toContain('bind:value={customFrom}');
  });
});
