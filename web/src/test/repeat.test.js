import { describe, it, expect } from 'vitest';
import { readFileSync } from 'fs';
import { join } from 'path';
import { startParts, repeatChoices, buildRepeat, repeatState, describeRepeat, ordinal } from '../lib/repeat.js';
import { eventFormSource } from './event-form-source.js';

// Repeating events
// (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
// The server is the authority on a rule; these hold the form to offering
// only choices the server will take, and the event page to describing the
// rule that was stored.

describe('repeat choices follow the start date', () => {
  it('reads the weekday off the digits, not through the browser zone', () => {
    // 2027-01-12 is a Tuesday whatever zone this test runs in.
    expect(startParts('2027-01-12T23:30')).toMatchObject({ day: 12, weekday: 'tu', nth: 2, isLast: false });
    expect(startParts('')).toBeNull();
    expect(startParts('2027-02-31T10:00')).toBeNull();
  });

  it('offers "last" only where the date is the last of its weekday', () => {
    const ids = (v) => repeatChoices(startParts(v)).map((c) => c.id);
    expect(ids('2027-01-12T19:00')).toEqual(['none', 'weekly', 'monthly_date', 'monthly_weekday']);
    // The fourth Tuesday of January 2027 is also its last.
    expect(ids('2027-01-26T19:00')).toEqual(['none', 'weekly', 'monthly_date', 'monthly_weekday', 'monthly_last']);
    // A fifth Friday is only ever "the last Friday".
    expect(ids('2027-01-29T19:00')).toEqual(['none', 'weekly', 'monthly_date', 'monthly_last']);
    expect(ids('')).toEqual(['none']);
  });

  it('always includes the start weekday in a weekly rule', () => {
    const parts = startParts('2027-01-12T19:00');
    expect(buildRepeat({ choice: 'weekly', interval: 2, weekdays: ['th'], until: '' }, parts))
      .toEqual({ freq: 'weekly', interval: 2, weekdays: ['tu', 'th'] });
    expect(buildRepeat({ choice: 'none' }, parts)).toBeNull();
    expect(buildRepeat({ choice: 'monthly_last', interval: 1, until: '2027-06-30' }, startParts('2027-01-26T19:00')))
      .toEqual({ freq: 'monthly_weekday', interval: 1, ordinal: -1, until: '2027-06-30' });
  });

  it('reads a stored rule back into the same form state', () => {
    const rule = { freq: 'weekly', interval: 2, weekdays: ['mo', 'we'], until: '2027-06-30' };
    const state = repeatState(rule);
    expect(buildRepeat(state, startParts('2027-03-01T18:30'))).toEqual(rule);
    expect(repeatState({ freq: 'monthly_weekday', ordinal: -1 }).choice).toBe('monthly_last');
    expect(repeatState(null).choice).toBe('none');
  });
});

describe('the event page says the rule that was stored', () => {
  it('describes each shape', () => {
    expect(describeRepeat({ freq: 'weekly', interval: 1, weekdays: ['tu'] })).toBe('Repeats every week on Tuesday');
    expect(describeRepeat({ freq: 'weekly', interval: 2, weekdays: ['mo', 'we', 'fr'] }))
      .toBe('Repeats every 2 weeks on Monday, Wednesday and Friday');
    expect(describeRepeat({ freq: 'monthly_weekday', interval: 1, ordinal: 2 }, '2027-02-10T00:00:00.000Z', 'America/New_York'))
      .toBe('Repeats every month on the second Tuesday');
    expect(describeRepeat({ freq: 'weekly', interval: 1, weekdays: ['tu'], until: '2027-06-30' }))
      .toBe('Repeats every week on Tuesday, until June 30, 2027');
    expect(describeRepeat(null)).toBe('');
  });

  it('names the day the series was started on, not the day this date fell on', () => {
    // A February date of a 31st-of-the-month series fell on the 28th.
    expect(describeRepeat({ freq: 'monthly_date', interval: 1, month_day: 31 }, '2027-02-28T17:00:00.000Z', 'America/New_York'))
      .toBe('Repeats every month on the 31st, or the last day of a shorter month');
    expect(ordinal(22)).toBe('22nd');
    expect(ordinal(11)).toBe('11th');
  });
});

describe('the pages wire the repeat control to its two edits', () => {
  const read = (p) => readFileSync(join(__dirname, '..', p), 'utf-8');
  const form = eventFormSource();
  const detail = read('pages/EventDetail.svelte');

  it('sends repeat on create and saves the series on the every-date edit', () => {
    expect(form).toMatch(/api\('events', \{ method: 'POST', body: repeatRule \? \{ \.\.\.body, repeat: repeatRule \} : body \}\)/);
    expect(form).toMatch(/api\(`event-series\/\$\{seriesId\}`/);
    // The retired label never comes back through this form.
    expect(form).not.toMatch(/recurrence/);
  });

  it('tells somebody editing one date that it leaves the series', () => {
    expect(form).toMatch(/Saving here changes this\s+date only, and it will no longer change with the others/);
  });

  it('sends the date a this-and-later edit starts from, and only then', () => {
    expect(form).toMatch(/from: fromDate \|\| undefined/);
    // Read once at load, so moving the start does not move the line.
    expect(form).toMatch(/if \(wholeSeries === 'from'\) fromDate = startsAt\.slice\(0, 10\)/);
  });

  it('warns before a save that changes which days the event falls on', () => {
    expect(form).toMatch(/daysOf\(repeatRule, startsAt\) !== loadedDays/);
    expect(form).toMatch(/links to\s+the old dates will stop working/);
  });

  it('offers the rule only to the people the server lets change it', () => {
    expect(detail).toMatch(/\{#if canEditSeries\}/);
    expect(detail).toMatch(/Stop repeating/);
  });
});
