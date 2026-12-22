/**
 * The events glimpse on the patch profile, and the date/time vocabulary
 * underneath it (docs/adr/046, CONTEXT.md "Upcoming events").
 *
 * Formatters are pure and tested as such. Markup and CSS are asserted
 * against source text — there is no Svelte render library in this project
 * (see patch-profile-window.test.js).
 */
import { describe, it, expect, vi, afterEach } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { resolve } from 'node:path';
import { socialHomeSource } from './socialHomeSource.js';
import {
  formatEventDate,
  formatEventDateStamped,
  formatEventDateLong,
  formatEventTime,
  formatRelative,
  upcomingFrom,
} from '../lib/datetime.js';

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

const AUG_2026 = '2026-08-12T19:30:00Z';

describe('the date densities are named, not re-derived', () => {
  // The compact density drops the year only while the year is implied, so
  // these assertions have to say when "now" is or they mean something
  // different every January.
  afterEach(() => { vi.useRealTimers(); });
  function pretendItIs(iso) {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(iso));
  }

  it('gives three distinct densities', () => {
    pretendItIs('2026-09-19T12:00:00Z');
    const compact = formatEventDate(AUG_2026);
    const stamped = formatEventDateStamped(AUG_2026);
    const long = formatEventDateLong(AUG_2026);

    expect(compact).not.toContain('2026');
    expect(stamped).toContain('2026');
    expect(long).toContain('2026');
    // The long form spells its words out; the stamped one abbreviates.
    expect(long.length).toBeGreaterThan(stamped.length);
  });

  // F-104. The compact density dropped the year unconditionally, and the
  // surfaces that use it are the ones that outlive a year: a patch's event
  // list is its whole calendar, a noticeboard keeps a notice as long as it
  // is useful, and formatRelative falls back here at thirty days. A member
  // read "Oct 28, rehearsal, upstairs room" as something to turn up to and
  // found 2025 on it only after clicking.
  it('carries the year once the date is not in this one', () => {
    pretendItIs('2027-02-01T12:00:00Z');
    expect(formatEventDate(AUG_2026)).toContain('2026');
  });

  it('still drops it inside the current year, which is the common case', () => {
    pretendItIs('2026-01-02T12:00:00Z');
    expect(formatEventDate(AUG_2026)).not.toContain('2026');
  });

  // The fallback is the whole reason this matters: past thirty days the
  // relative form hands over to the compact one, at exactly the point the
  // year stops being implied.
  it('reaches formatRelative, which falls back to it past thirty days', () => {
    pretendItIs('2027-02-01T12:00:00Z');
    expect(formatRelative(AUG_2026)).toContain('2026');
  });

  it('returns empty for a missing timestamp rather than "Invalid Date"', () => {
    for (const fn of [formatEventDate, formatEventDateStamped, formatEventDateLong, formatEventTime, formatRelative]) {
      expect(fn('')).toBe('');
      expect(fn(null)).toBe('');
      expect(fn(undefined)).toBe('');
    }
  });
});

describe('clock time and elapsed time are different functions', () => {
  // They were both called formatTime in different files. That is the bug
  // this naming fixes — deduplication was never the point.
  it('formats a clock time', () => {
    expect(formatEventTime(AUG_2026)).toMatch(/^\d{1,2}:\d{2}\s?(AM|PM)$/i);
  });

  it('formats elapsed time, counting from now', () => {
    expect(formatRelative(new Date().toISOString())).toBe('just now');
    expect(formatRelative(new Date(Date.now() - 5 * 60_000).toISOString())).toBe('5m ago');
    expect(formatRelative(new Date(Date.now() - 3 * 3_600_000).toISOString())).toBe('3h ago');
    expect(formatRelative(new Date(Date.now() - 4 * 86_400_000).toISOString())).toBe('4d ago');
  });

  it('falls back to a compact date once "ago" stops being useful', () => {
    const longAgo = new Date(Date.now() - 200 * 86_400_000).toISOString();
    expect(formatRelative(longAgo)).toBe(formatEventDate(longAgo));
  });
});

describe('a list that says upcoming asks for upcoming', () => {
  // GET /api/v1/events has no default lower bound and sorts ascending, so
  // omitting `from` returns a patch's *oldest* events under a heading that
  // promises the opposite.
  it('upcomingFrom is an instant, not a date', () => {
    expect(upcomingFrom()).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/);
  });

  it.each([
    ['components/PatchProfileGlimpses.svelte'],
    ['pages/Dashboard.svelte'],
    ['pages/RemotePatch.svelte'],
  ])('%s bounds its events fetch', (file) => {
    const src = source(file);
    expect(src).toContain('upcomingFrom');
    expect(src).toMatch(/events\?[^`'"]*from=/);
  });
});

describe('the event row stacks instead of clipping', () => {
  const src = source('components/PatchProfileGlimpses.svelte');

  // The old row was date | title | location on one line, where location
  // was flex-shrink: 0 and the title carried the ellipsis — so a postal
  // address squeezed the title to a single letter.
  it('puts date and time in their own column, title and location in another', () => {
    expect(src).toMatch(/<span class="event-when">[\s\S]*event-date[\s\S]*event-time[\s\S]*<\/span>/);
    expect(src).toMatch(/<span class="event-info">[\s\S]*event-name[\s\S]*event-location[\s\S]*<\/span>/);
  });

  it('lets the info block shrink, which is what makes the ellipsis work', () => {
    expect(src).toMatch(/\.event-info\s*\{[^}]*min-width:\s*0/);
  });

  it('clamps the location to one line rather than letting it push the title', () => {
    expect(src).toMatch(/\.event-location\s*\{[^}]*text-overflow:\s*ellipsis/);
    expect(src).toMatch(/\.event-location\s*\{[^}]*white-space:\s*nowrap/);
    expect(src).not.toMatch(/\.event-location\s*\{[^}]*flex-shrink:\s*0/);
  });

  it('leaves the governance rows on one line', () => {
    expect(src).toMatch(/\.row-item\s*\{[^}]*align-items:\s*center/);
    // .event-name used to share the ellipsis rule with .row-title; the two
    // now sit in different layouts and must not be re-merged.
    expect(src).not.toMatch(/\.event-name,\s*\n?\s*\.row-title/);
  });

  // The glimpse order is an ADR 042 decision (revised: about before
  // events), and nothing pinned it, so it could drift from the record
  // silently. Leading with About gives the event titles below it an owner,
  // at the cost of one flick of scroll on a phone — a trade taken
  // deliberately, see the revision note in ADR 042.
  it('puts About above Events', () => {
    const about = src.indexOf('{#if showAbout}');
    const events = src.indexOf('{#if showEvents}');
    expect(about).toBeGreaterThan(-1);
    expect(events).toBeGreaterThan(-1);
    expect(about).toBeLessThan(events);
  });

  it('shows three events, not the five it used to fetch', () => {
    expect(src).toMatch(/GLIMPSE_EVENTS\s*=\s*3/);
    expect(src).toMatch(/limit=\$\{GLIMPSE_EVENTS\}/);
  });
});

describe('a count is a count, never the length of a capped page', () => {
  it('the profile reads the server total', () => {
    const src = source('components/PatchProfileStats.svelte');
    expect(src).toMatch(/stat\(node\.upcoming_event_count, 'upcoming event', 'upcoming events'/);
    expect(src).not.toMatch(/recentEvents\.length[^)]*'upcoming event/);
  });

  it('SocialHome does not call an all-time count "upcoming"', () => {
    const src = socialHomeSource();
    // The cards print upcoming_event_count as "upcoming"; what must never
    // wear the word is the all-time event_count.
    expect(src).not.toMatch(/(?<!upcoming_)event_count[^}]*\}\s*-?\s*Upcoming/i);
  });
});

describe('no page re-derives a formatter', () => {
  it('leaves date and time formatting to lib/datetime.js', () => {
    const dir = resolve(process.cwd(), 'src', 'pages');
    const offenders = readdirSync(dir)
      .filter((f) => f.endsWith('.svelte'))
      .filter((f) => /function\s+format(Date|Time|EventDate|EventTime)\s*\(/.test(
        readFileSync(resolve(dir, f), 'utf8'),
      ));
    expect(offenders).toEqual([]);
  });
});
