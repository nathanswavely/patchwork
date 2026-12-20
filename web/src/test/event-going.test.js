import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// Going (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md): a
// private mark and a blunt count. These hold the page to the record's
// shape; whether it renders is checked in the running app.

function source(relPath) {
  return readFileSync(resolve(process.cwd(), 'src', relPath), 'utf8');
}

describe('the event page lets a person say they are going', () => {
  const src = source('pages/EventDetail.svelte');

  it('marks and unmarks through the one path', () => {
    expect(src).toContain("await api(`events/${event.id}/going`, { method: next ? 'PUT' : 'DELETE' })");
  });

  it('offers it only to a signed-in reader of a published event', () => {
    expect(src).toMatch(/canMarkGoing = \$derived\(\s*!!event && !!getUser\(\) && event\.status === 'active'/);
  });

  it('reads only the viewer\'s own state and the host\'s number', () => {
    expect(src).toContain('event.viewer_going');
    // Zero is a real answer for a host, so presence is the test.
    expect(src).toContain("typeof event.going_count === 'number'");
    expect(src).toContain('event.going_count === 0');
    expect(src).toContain('1 person says they are going.');
    expect(src).not.toContain("event.going === ");
    expect(src).not.toContain('A few people');
  });

  it('says who can see what', () => {
    // A host sees an exact number, so the promise is about the name. The
    // older sentence said nobody could see that you are going, which one
    // mark on a small event makes untrue.
    expect(src).toContain('Hosts see a count, never your name.');
    expect(src).toContain('Nobody sees names.');
    expect(src).not.toContain('Nobody can see that you are going');
  });

  it('never asks for or draws a list of people going', () => {
    for (const file of ['pages/EventDetail.svelte', 'pages/EventsPage.svelte', 'components/EventListRow.svelte', 'pages/Dashboard.svelte', 'pages/RemotePatch.svelte']) {
      const text = source(file);
      expect(text).not.toMatch(/going\/(people|names|list|attendees)/);
      expect(text).not.toMatch(/attendees/i);
    }
  });
});

describe('a marked event says so on the viewer\'s own lists', () => {
  it('on the events page and on Home', () => {
    expect(source('components/EventListRow.svelte')).toContain('{#if event.viewer_going}');
    expect(source('pages/Dashboard.svelte')).toContain('{#if event.viewer_going}');
  });
});

describe('another quilt stays a doorway (docs/adr/024)', () => {
  it('the remote patch card offers no Going control', () => {
    expect(source('pages/RemotePatch.svelte')).not.toMatch(/\/going/);
  });
});

describe('a marked event on a patch you do not follow survives a filter', () => {
  const src = source('pages/EventsPage.svelte');

  it('adds that patch to the map the filter reads', () => {
    // The scope=my tree deliberately leaves the patch out, so the page
    // reads it by its own address when a filter is on.
    expect(src).toContain("if (quiltScope === 'my' && filterActive) await addMarkedPatches(events);");
    expect(src).toContain('const data = await api(`nodes/${e.node_slug}`);');
  });

  it('still finds it by name when the patch cannot be read', () => {
    expect(src).toContain("return { id: e.node_id, name: e.node_name, description: '', tags: [] };");
  });
});

describe('Home does not call a marked event one of your patches', () => {
  it('says calendar, which is true of both kinds of row', () => {
    const src = source('pages/Dashboard.svelte');
    expect(src).toContain('upcoming on your calendar');
    expect(src).not.toContain('upcoming on your patches');
  });
});
