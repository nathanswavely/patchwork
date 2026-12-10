import { describe, it, expect } from 'vitest';
import { parseCsv, rowsToEvents, TEMPLATE_CSV } from '../lib/eventCsv.js';

describe('parseCsv', () => {
  it('handles quoted fields, escaped quotes, and CRLF', () => {
    const rows = parseCsv('a,"b,1","say ""hi"""\r\nc,d,e\r\n');
    expect(rows).toEqual([
      ['a', 'b,1', 'say "hi"'],
      ['c', 'd', 'e'],
    ]);
  });

  it('handles embedded newlines inside quotes and a BOM', () => {
    const rows = parseCsv('﻿title,notes\nShow,"line one\nline two"\n');
    expect(rows).toEqual([
      ['title', 'notes'],
      ['Show', 'line one\nline two'],
    ]);
  });
});

describe('rowsToEvents', () => {
  it('maps aliased headers and forgiving date formats', () => {
    const rows = parseCsv(
      'Event Name,Date,Start Time,Venue,Details\n' +
        'Opening Night,7/25/2026,7:00 PM,Main Stage,First show\n' +
        'Talk,2026-08-01,18:30,Gallery,\n'
    );
    const { events, errors } = rowsToEvents(rows);
    expect(errors).toEqual([]);
    expect(events).toHaveLength(2);
    expect(events[0].title).toBe('Opening Night');
    expect(events[0].location).toBe('Main Stage');
    expect(events[0].description).toBe('First show');
    // 7:00 PM local on July 25 2026 — round-trips through local tz.
    const d = new Date(events[0].starts_at);
    expect([d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes()]).toEqual([2026, 6, 25, 19, 0]);
    const d2 = new Date(events[1].starts_at);
    expect([d2.getHours(), d2.getMinutes()]).toEqual([18, 30]);
  });

  it('supports a combined start column and time-only ends', () => {
    const rows = parseCsv('title,start,end\nLate Show,7/25/2026 10:00 PM,1:00 AM\n');
    const { events, errors } = rowsToEvents(rows);
    expect(errors).toEqual([]);
    const start = new Date(events[0].starts_at);
    const end = new Date(events[0].ends_at);
    expect(end > start).toBe(true);
    expect(end.getDate()).toBe(start.getDate() + 1); // past-midnight show rolls to next day
  });

  it('reports row-numbered errors and skips blank lines', () => {
    const rows = parseCsv('title,date\nGood,2026-08-01\n,\nBad,not-a-date\n');
    const { events, errors } = rowsToEvents(rows);
    expect(events).toHaveLength(1);
    expect(errors).toHaveLength(1);
    expect(errors[0].row).toBe(3);
    expect(errors[0].message).toContain('not-a-date');
  });

  it('rejects files without a recognizable title or date column', () => {
    const { errors } = rowsToEvents(parseCsv('foo,bar\n1,2\n'));
    expect(errors.length).toBeGreaterThan(0);
  });

  it('the shipped template parses cleanly', () => {
    const { events, errors } = rowsToEvents(parseCsv(TEMPLATE_CSV));
    expect(errors).toEqual([]);
    expect(events).toHaveLength(2);
    expect(events[0].ends_at).toBeDefined();
    expect(events[1].ends_at).toBeUndefined();
    // The template carries a link column, and the empty cell stays empty
    // rather than becoming a link to nowhere (docs/adr/079).
    expect(events[0].event_url).toBe('https://example.org/tickets/opening-night');
    expect(events[1].event_url).toBeUndefined();
  });

  // The event's own page out on the web (docs/adr/079). Spreadsheets call
  // this column a dozen things and half of them leave the scheme off.
  it('reads a link column under its many names', () => {
    const { events, errors } = rowsToEvents(
      parseCsv('title,date,Tickets\nOpening,2026-08-01,https://venue.example/opening\n')
    );
    expect(errors).toEqual([]);
    expect(events[0].event_url).toBe('https://venue.example/opening');
  });

  it('adds the scheme a spreadsheet left off', () => {
    const { events, errors } = rowsToEvents(
      parseCsv('title,date,link\nOpening,2026-08-01,venue.example/opening\n')
    );
    expect(errors).toEqual([]);
    expect(events[0].event_url).toBe('https://venue.example/opening');
  });

  it('fails the row when the link is not a link', () => {
    const { events, errors } = rowsToEvents(
      parseCsv(
        'title,date,link\n' +
          'Good,2026-08-01,https://venue.example/x\n' +
          'Bad,2026-08-02,"ask at the door, maybe"\n'
      )
    );
    expect(events).toHaveLength(1);
    expect(errors).toHaveLength(1);
    expect(errors[0].row).toBe(2);
  });
});

// An optional column for an uploader who knows whether AI wrote the
// description (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). A
// blank cell sends nothing, so the row stays unanswered.
describe('the ai_use column', () => {
  it('passes a known answer through and leaves a blank one out', () => {
    const rows = parseCsv(
      'title,date,time,ai_use\n' +
        'Opening Night,2026-09-12,7:00 PM,Generated\n' +
        'Artist Talk,2026-09-19,6:30 PM,\n'
    );
    const { events, errors } = rowsToEvents(rows);
    expect(errors).toEqual([]);
    expect(events[0].ai_use).toBe('generated');
    expect('ai_use' in events[1]).toBe(false);
  });

  it('refuses a value that is not one of the three', () => {
    const rows = parseCsv('title,date,time,ai_use\nOpening Night,2026-09-12,7:00 PM,maybe\n');
    const { events, errors } = rowsToEvents(rows);
    expect(events).toHaveLength(0);
    expect(errors[0].message).toMatch(/none, assisted or generated/);
  });
});

describe('the admission column', () => {
  it('carries paid, and leaves a blank cell unsaid', () => {
    const rows = parseCsv(
      'title,date,time,admission\n' +
        'Opening Night,2026-09-12,7:00 PM,Paid\n' +
        'Workshop,2026-09-20,1:00 PM,\n',
    );
    const { events, errors } = rowsToEvents(rows);
    expect(errors).toEqual([]);
    expect(events[0].admission).toBe('paid');
    expect('admission' in events[1]).toBe(false);
  });

  it('refuses a price in the cell, and "free", which is not an answer', () => {
    for (const cell of ['$10', 'free']) {
      const rows = parseCsv(`title,date,time,admission\nOpening Night,2026-09-12,7:00 PM,${cell}\n`);
      const { errors } = rowsToEvents(rows);
      expect(errors).toHaveLength(1);
      expect(errors[0].message).toContain('has to be paid');
    }
  });

  it('never reads a price or cost column, or a description, as an answer', () => {
    const rows = parseCsv(
      'title,date,time,price,cost,description\n' +
        'Opening Night,2026-09-12,7:00 PM,25,paid,Tickets $25 at the door\n',
    );
    const { events, errors } = rowsToEvents(rows);
    expect(errors).toEqual([]);
    expect('admission' in events[0]).toBe(false);
  });
});
