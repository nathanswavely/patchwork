import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import {
  askingFromPayload, createdRequests, datesOf, glimpseOfRequests, emptyRequest, helperWord, kindsToEnter, listLabel, peopleToChoose, placesTaken,
  requestBody, requestProblem, rowDetail, sameIds, stateWord, whenWords, whoFor,
} from '../lib/helpRequests.js';

const shipped = (file) => readFileSync(resolve(process.cwd(), 'src', file), 'utf8');

describe('what a request says', () => {
  it('has a word for every state the server keeps', () => {
    expect(['received', 'open', 'given', 'confirmed', 'declined', 'withdrawn'].map(stateWord))
      .toEqual(['New', 'Open', 'Given', 'Done', 'Declined', 'Withdrawn']);
  });

  it('counts a filter from the server, and All carries none', () => {
    expect(listLabel('received', { received: 3 })).toBe('New (3)');
    expect(listLabel('open', {})).toBe('Open (0)');
    expect(listLabel('all', { received: 3 })).toBe('All');
  });

  it('keeps a bare date a date and never moves it a day', () => {
    expect(whenWords({ wanted_at: '2026-03-14' }, 'America/Los_Angeles')).toBe('Mar 14, 2026');
    expect(whenWords({ wanted_at: '2026-03-14', wanted_until: '2026-03-16' })).toBe('Mar 14, 2026 to Mar 16, 2026');
    expect(whenWords({ wanted_at: null })).toBe('');
  });

  it('names who it is for only where the view carries it', () => {
    expect(whoFor({ recipient: { name: 'Ruth' } }, 'The Selvage')).toBe('Ruth');
    expect(whoFor({ for_patch: true, recipient: null }, 'The Selvage')).toBe('The Selvage');
    // Offered: no recipient key at all.
    expect(whoFor({ for_patch: false }, 'The Selvage')).toBe('');
  });

  it('counts only people who accepted against the places wanted', () => {
    expect(placesTaken({ helpers: [{ accepted: true }, { accepted: false }] })).toBe(1);
    expect(placesTaken({})).toBe(0);
  });

  it('joins the area and the date on a row', () => {
    expect(rowDetail({ area_name: 'West End', wanted_at: '2026-03-14' })).toBe('West End · Mar 14, 2026');
    expect(rowDetail({})).toBe('');
  });

  it('says where a helper stands', () => {
    expect([{}, { accepted: true }, { accepted: true, given: true }].map(helperWord)).toEqual(['Asked', 'Accepted', 'Gave it']);
  });
});

describe('a request a coordinator takes down', () => {
  const ok = { ...emptyRequest(), kind_id: 'k', name: 'Ruth', contact: '555 0100', description: 'A lift on Tuesday' };

  it('needs a help type, a person and what is needed', () => {
    expect(requestProblem(emptyRequest())).toBe('Choose a help type.');
    expect(requestProblem({ ...ok, name: ' ' })).toBe('Say who it is for.');
    expect(requestProblem({ ...ok, contact: '' })).toBe('Say how to reach them.');
    expect(requestProblem({ ...ok, description: '' })).toBe('Say what is needed.');
    expect(requestProblem(ok)).toBe('');
  });

  it('needs no name when it is the patch\'s own', () => {
    expect(requestProblem({ ...ok, for: 'patch', name: '', contact: '' })).toBe('');
  });

  it('holds the people needed to what the server takes, and a date to once', () => {
    expect(requestProblem({ ...ok, hands_wanted: 0 })).toBe('People needed is from 1 to 20.');
    expect(requestProblem({ ...ok, hands_wanted: 21 })).toBe('People needed is from 1 to 20.');
    expect(requestProblem({ ...ok, dates: ['2026-03-14', '2026-03-14'] })).toBe('A date is listed twice.');
  });

  it('sends a person or the patch, never both', () => {
    const person = requestBody({ ...ok, contact: ' 555 0100 ' });
    expect(person.for).toMatchObject({ name: 'Ruth', contact: '555 0100' });
    expect('for_patch' in person).toBe(false);
    const patch = requestBody({ ...ok, for: 'patch' });
    expect(patch.for_patch).toBe(true);
    expect('for' in patch).toBe(false);
  });

  it('sends one date as wanted_at and several as dates, alone', () => {
    expect(datesOf({ dates: ['', ' 2026-03-14 '] })).toEqual(['2026-03-14']);
    const one = requestBody({ ...ok, dates: ['2026-03-14'] });
    expect(one.wanted_at).toBe('2026-03-14');
    expect('dates' in one).toBe(false);
    const several = requestBody({ ...ok, dates: ['2026-03-14', '2026-03-21'] });
    expect(several.dates).toEqual(['2026-03-14', '2026-03-21']);
    expect('wanted_at' in several).toBe(false);
    const none = requestBody(ok);
    expect('wanted_at' in none || 'dates' in none).toBe(false);
  });

  it('sends no area as null, which is Not sure', () => {
    expect(requestBody(ok).area_id).toBe(null);
    expect(requestBody({ ...ok, area_id: 'a1' }).area_id).toBe('a1');
  });

  it('reads back one request or one per date', () => {
    expect(createdRequests({ id: 'r1' })).toEqual([{ id: 'r1' }]);
    expect(createdRequests({ group_id: 'g', requests: [{ id: 'r1' }, { id: 'r2' }] })).toHaveLength(2);
    expect(createdRequests(null)).toEqual([]);
  });

  it('offers every help type that is on, whoever may ask for it', () => {
    expect(kindsToEnter([{ id: 'a', active: true, asks_from: 'nobody' }, { id: 'b', active: false }]).map((k) => k.id)).toEqual(['a']);
  });
});

describe('choosing who helps', () => {
  it('lists the people on it first and never anyone twice', () => {
    const list = peopleToChoose({
      helpers: [{ user_id: 'u1', accepted: true }],
      candidates: [{ user_id: 'u1' }, { user_id: 'u2' }],
    });
    expect(list.map((p) => [p.user_id, p.on])).toEqual([['u1', true], ['u2', false]]);
  });

  it('knows when the ticks name the same people', () => {
    expect(sameIds(['a', 'b'], ['b', 'a'])).toBe(true);
    expect(sameIds(['a'], ['a', 'b'])).toBe(false);
  });
});

describe('the pages ask the server and offer only what it allows', () => {
  const page = shipped('pages/PatchHelpRequest.svelte');
  const list = shipped('components/HelpRequests.svelte');

  it('reads a request by its id and acts through its own routes', () => {
    expect(page).toContain('api(`help/requests/${asked}`)');
    expect(page).toContain('api(`help/requests/${id}/${path}`, { method: \'POST\', ...options })');
    expect(page).toContain("act('helpers', { method: 'PUT', body: { user_ids: chosen } })");
  });

  it('shows a button only where can says it will work', () => {
    for (const key of ['review', 'accept', 'mark_given', 'confirm', 'not_done', 'decline_offer', 'decline', 'withdraw', 'assign']) {
      expect(page, key).toContain(`can.${key}`);
    }
  });

  it('reads the list a page at a time', () => {
    expect(list).toContain("nextCursor = data?.next_cursor || '';");
    expect(list).toContain('api(`nodes/${slug}/help/requests?${query(which, nextCursor)}`)');
  });

  it('puts the coordinators\' requests first and keeps a volunteer\'s own list to volunteers', () => {
    const sections = shipped('lib/helpSections.js');
    expect(sections.indexOf("id: 'requests'")).toBeLessThan(sections.indexOf("id: 'volunteers'"));
    expect(sections).toContain("{ id: 'yours', label: 'Your help', component: HelpYours, forCoordinators: false, forVolunteers: true }");
  });
});

describe('a member\'s requests on the patch page', () => {
  const mine = {
    helping: [
      { id: 'h1', kind_name: 'Rides', state: 'open', my_help: { accepted: true } },
      { id: 'h2', kind_name: 'Meals', state: 'open', my_help: { accepted: false }, area_name: 'West End' },
      { id: 'h3', kind_name: 'Rides', state: 'confirmed', my_help: { accepted: true, given: true } },
    ],
    asked: [
      { id: 'a1', kind_name: 'Yard work', state: 'received' },
      { id: 'a2', kind_name: 'Rides', state: 'given' },
      { id: 'a3', kind_name: 'Rides', state: 'declined' },
    ],
  };

  it('leads with what is theirs to answer and leaves out what is finished', () => {
    const rows = glimpseOfRequests(mine);
    expect(rows.map((r) => r.id)).toEqual(['h2', 'a2', 'h1']);
    expect(rows[0].detail).toBe('Waiting for your answer · West End');
    expect(rows[1].detail).toBe('Given, was it done?');
    expect(rows[2].detail).toBe('You are helping');
  });

  it('says where an ask of their own stands', () => {
    expect(glimpseOfRequests({ asked: [mine.asked[0]] })[0].detail).toBe('You asked · New');
    expect(glimpseOfRequests(null)).toEqual([]);
  });
});

describe('a member asking for themselves', () => {
  const ask = { ...emptyRequest('ask'), kind_id: 'k', description: 'Leaves raked' };

  it('names nobody and needs no contact', () => {
    expect(emptyRequest('ask').for).toBe('self');
    expect(requestProblem(ask)).toBe('');
    expect(requestProblem({ ...ask, description: '' })).toBe('Say what you need.');
  });

  it('sends neither for nor for_patch, and contact only when given', () => {
    const body = requestBody(ask);
    expect('for' in body || 'for_patch' in body || 'contact' in body).toBe(false);
    expect(requestBody({ ...ask, contact: ' 555 0100 ' }).contact).toBe('555 0100');
  });

  it('reads what may be asked for, always as arrays', () => {
    expect(askingFromPayload(null)).toEqual({ kinds: [], areas: [], may_ask: false });
    expect(askingFromPayload({ kinds: [{ id: 'k' }], areas: [], viewer: { may_ask: true } }).may_ask).toBe(true);
  });

  it('asks the one read made for it and offers the door to the patch\'s own people', () => {
    expect(shipped('pages/PatchHelpAsk.svelte')).toContain('api(`nodes/${forSlug}/help/asking`)');
    expect(shipped('components/PatchProfileHead.svelte')).toContain("loaded?.takesRequests === true && !isUnclaimed && !isBanned");
  });
});
