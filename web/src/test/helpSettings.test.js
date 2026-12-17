import { describe, it, expect } from 'vitest';
import {
  helpFromPayload, kindFromPayload,
  areasBody, areasProblem, sameAreas,
  kindDraft, newKindBody, kindBody, kindNameProblem, kindProblem, sameKind,
  coordinatorRows, coordinatorsBody, coordinatorsProblem, sameCoordinators, coveringNothing,
  MAX_AREAS, MAX_AREA_NAME, MAX_KINDS, MAX_KIND_NAME, MAX_KIND_DESCRIPTION,
  MAX_GUIDELINES, MAX_QUESTIONS, MAX_QUESTION_PROMPT, MAX_COORDINATORS, NOT_SURE,
} from '../lib/helpSettings.js';

const areas = [{ id: 'a1', name: 'Southeast' }, { id: 'a2', name: 'West End' }];

const kind = {
  id: 'k1',
  name: 'Rides',
  description: 'A lift to an appointment',
  active: false,
  volunteers_ask: true,
  guidelines_ask: 'For anyone in the city.',
  guidelines_volunteer: 'Adults with a car.',
  questions: [{ id: 'q1', prompt: 'Do you have a car?', required: true }],
  coordinators: [
    { user_id: 'u1', username: 'tam', display_name: 'Tam', all_areas: true, area_ids: [] },
    { user_id: 'u2', username: 'ines', display_name: 'Ines', all_areas: false, area_ids: ['a2'] },
  ],
};

describe('the limits are the ones the server keeps', () => {
  it('states each one', () => {
    expect([
      MAX_AREAS, MAX_AREA_NAME, MAX_KINDS, MAX_KIND_NAME, MAX_KIND_DESCRIPTION,
      MAX_GUIDELINES, MAX_QUESTIONS, MAX_QUESTION_PROMPT, MAX_COORDINATORS,
    ]).toEqual([40, 60, 12, 60, 500, 4000, 5, 200, 30]);
    expect(NOT_SURE).toBe('Not sure');
  });
});

describe('reading the payload', () => {
  it('makes every list an array', () => {
    expect(helpFromPayload(null)).toEqual({ can_manage: false, areas: [], kinds: [] });
    const help = helpFromPayload({ can_manage: true, kinds: [{ id: 'k', name: 'Meals' }] });
    expect(help.can_manage).toBe(true);
    expect(help.kinds[0].questions).toEqual([]);
    expect(help.kinds[0].coordinators).toEqual([]);
    expect(help.kinds[0].active).toBe(true);
  });

  it('keeps a kind that is off as off', () => {
    expect(kindFromPayload(kind).active).toBe(false);
  });
});

describe('areas', () => {
  it('sends the whole list in order, an id only for a row that has one', () => {
    expect(areasBody([{ id: 'a2', name: ' West End ' }, { key: 'new-1', id: '', name: 'Cabbage Hill' }, { id: 'a1', name: 'Southeast' }])).toEqual({
      areas: [
        { id: 'a2', name: 'West End' },
        { id: '', name: 'Cabbage Hill' },
        { id: 'a1', name: 'Southeast' },
      ],
    });
    expect(areasBody([])).toEqual({ areas: [] });
  });

  it('accepts an ordinary list and an empty one', () => {
    expect(areasProblem(areas)).toBe('');
    expect(areasProblem([])).toBe('');
  });

  it('refuses a row with no name', () => {
    expect(areasProblem([{ id: '', name: '  ' }])).toMatch(/needs a name/);
  });

  it('refuses a name over the limit and accepts one at it', () => {
    expect(areasProblem([{ id: '', name: 'x'.repeat(MAX_AREA_NAME) }])).toBe('');
    expect(areasProblem([{ id: '', name: 'x'.repeat(MAX_AREA_NAME + 1) }])).toMatch(/up to 60/);
  });

  it('refuses the same name twice, whatever the capitals', () => {
    expect(areasProblem([{ id: 'a1', name: 'Southeast' }, { id: '', name: 'southeast ' }])).toMatch(/Two areas/);
  });

  it('refuses the name every list already ends with', () => {
    expect(areasProblem([{ id: '', name: 'not sure' }])).toMatch(/Not sure/);
  });

  it('refuses more than forty', () => {
    const many = Array.from({ length: MAX_AREAS + 1 }, (_, i) => ({ id: '', name: `Area ${i}` }));
    expect(areasProblem(many.slice(0, MAX_AREAS))).toBe('');
    expect(areasProblem(many)).toMatch(/Up to 40/);
  });

  it('tells a changed list from an unchanged one', () => {
    expect(sameAreas(areas, [{ key: 'a1', id: 'a1', name: 'Southeast' }, { key: 'a2', id: 'a2', name: 'West End' }])).toBe(true);
    expect(sameAreas(areas, areas.slice().reverse())).toBe(false);
    expect(sameAreas(areas, [areas[0]])).toBe(false);
  });
});

describe('a kind of help', () => {
  it('creates with a name and a description', () => {
    expect(newKindBody({ name: ' Rides ', description: ' A lift ' })).toEqual({ name: 'Rides', description: 'A lift' });
  });

  it('sends back every field the kind carries, and coordinators by their own door', () => {
    const body = kindBody(kindDraft(kind), kind.active, kind.volunteers_ask);
    expect(Object.keys(body).sort()).toEqual(
      ['active', 'description', 'guidelines_ask', 'guidelines_volunteer', 'name', 'questions', 'volunteers_ask'],
    );
    expect(body).toEqual({
      name: 'Rides',
      description: 'A lift to an appointment',
      active: false,
      volunteers_ask: true,
      guidelines_ask: 'For anyone in the city.',
      guidelines_volunteer: 'Adults with a car.',
      questions: [{ id: 'q1', prompt: 'Do you have a car?', required: true }],
    });
  });

  it('sends a new question with an empty id', () => {
    const draft = kindDraft(kind);
    draft.questions.push({ id: '', prompt: ' Evenings? ', required: false });
    expect(kindBody(draft, true).questions[1]).toEqual({ id: '', prompt: 'Evenings?', required: false });
  });

  it('wants a name, once in the patch', () => {
    expect(kindNameProblem('')).toMatch(/needs a name/);
    expect(kindNameProblem('x'.repeat(MAX_KIND_NAME + 1))).toMatch(/at most 60/);
    expect(kindNameProblem('rides', [kind])).toMatch(/already exists/);
    expect(kindNameProblem('Meals', [kind])).toBe('');
  });

  it('holds the form to the lengths', () => {
    const draft = kindDraft(kind);
    expect(kindProblem(draft)).toBe('');
    expect(kindProblem({ ...draft, description: 'x'.repeat(MAX_KIND_DESCRIPTION + 1) })).toMatch(/at most 500/);
    expect(kindProblem({ ...draft, guidelines_ask: 'x'.repeat(MAX_GUIDELINES + 1) })).toMatch(/up to 4000/);
    expect(kindProblem({ ...draft, guidelines_volunteer: 'x'.repeat(MAX_GUIDELINES + 1) })).toMatch(/up to 4000/);
    expect(kindProblem({ ...draft, guidelines_volunteer: 'x'.repeat(MAX_GUIDELINES) })).toBe('');
  });

  it('holds the questions to five, each with words, each within its length', () => {
    const draft = kindDraft(kind);
    const q = (prompt) => ({ id: '', prompt, required: false });
    expect(kindProblem({ ...draft, questions: Array.from({ length: MAX_QUESTIONS }, () => q('Why?')) })).toBe('');
    expect(kindProblem({ ...draft, questions: Array.from({ length: MAX_QUESTIONS + 1 }, () => q('Why?')) })).toMatch(/Up to 5/);
    expect(kindProblem({ ...draft, questions: [q(' ')] })).toMatch(/needs text/);
    expect(kindProblem({ ...draft, questions: [q('x'.repeat(MAX_QUESTION_PROMPT + 1))] })).toMatch(/at most 200/);
  });

  it('tells a changed form from an unchanged one', () => {
    const draft = kindDraft(kind);
    expect(sameKind(draft, kind)).toBe(true);
    draft.questions[0].required = false;
    expect(sameKind(draft, kind)).toBe(false);
  });
});

describe('coordinators', () => {
  it('sends the whole set, ids only', () => {
    expect(coordinatorsBody(coordinatorRows(kind), areas)).toEqual({
      coordinators: [
        { user_id: 'u1', all_areas: true, area_ids: [] },
        { user_id: 'u2', all_areas: false, area_ids: ['a2'] },
      ],
    });
    expect(coordinatorsBody([], areas)).toEqual({ coordinators: [] });
  });

  it('names no area for a grant that covers every one', () => {
    const rows = [{ user_id: 'u1', all_areas: true, area_ids: ['a1'] }];
    expect(coordinatorsBody(rows, areas).coordinators[0].area_ids).toEqual([]);
  });

  it('drops an area the patch no longer keeps', () => {
    const rows = [{ user_id: 'u2', all_areas: false, area_ids: ['gone', 'a2'] }];
    expect(coordinatorsBody(rows, areas).coordinators[0].area_ids).toEqual(['a2']);
  });

  it('covers everything in a patch that keeps no areas', () => {
    const rows = [{ user_id: 'u2', all_areas: false, area_ids: ['a2'] }];
    expect(coordinatorsBody(rows, [])).toEqual({ coordinators: [{ user_id: 'u2', all_areas: true, area_ids: [] }] });
    expect(coordinatorsProblem(rows, [])).toBe('');
  });

  it('wants an area from a grant that names areas', () => {
    const rows = [{ user_id: 'u2', display_name: 'Ines', all_areas: false, area_ids: [] }];
    expect(coordinatorsProblem(rows, areas)).toBe('Choose at least one area for Ines, or Every area.');
    expect(coordinatorsProblem([{ user_id: 'u2', all_areas: false, area_ids: ['gone'] }], areas)).toMatch(/at least one area/);
    expect(coordinatorsProblem(coordinatorRows(kind), areas)).toBe('');
  });

  it('refuses more than thirty', () => {
    const many = Array.from({ length: MAX_COORDINATORS + 1 }, (_, i) => ({ user_id: `u${i}`, all_areas: true, area_ids: [] }));
    expect(coordinatorsProblem(many.slice(0, MAX_COORDINATORS), areas)).toBe('');
    expect(coordinatorsProblem(many, areas)).toMatch(/Up to 30/);
  });

  it('tells a changed set from an unchanged one', () => {
    const rows = coordinatorRows(kind);
    expect(sameCoordinators(rows, kind, areas)).toBe(true);
    rows[1].area_ids = ['a1', 'a2'];
    expect(sameCoordinators(rows, kind, areas)).toBe(false);
    expect(sameCoordinators(coordinatorRows(kind).slice(0, 1), kind, areas)).toBe(false);
  });

  it('does not mind the order areas come back in', () => {
    const both = { coordinators: [{ user_id: 'u2', all_areas: false, area_ids: ['a2', 'a1'] }] };
    expect(sameCoordinators([{ user_id: 'u2', all_areas: false, area_ids: ['a1', 'a2'] }], both, areas)).toBe(true);
  });

  // The server leaves a grant naming no area when its last area is removed.
  it('offers a grant that covers nothing for saving, untouched', () => {
    const left = { coordinators: [{ user_id: 'u2', username: 'ines', display_name: 'Ines', all_areas: false, area_ids: [] }] };
    expect(coveringNothing(left, areas).map((c) => c.user_id)).toEqual(['u2']);
    expect(coveringNothing(kind, areas)).toEqual([]);
    // Where areas remain, the row says an area has to be chosen.
    expect(coordinatorsProblem(coordinatorRows(left), areas)).toMatch(/at least one area for Ines/);
    // Where none remain, saving has the grant cover everything, and that is a change.
    expect(coveringNothing(left, [])).toHaveLength(1);
    expect(sameCoordinators(coordinatorRows(left), left, [])).toBe(false);
    expect(coordinatorsBody(coordinatorRows(left), []).coordinators[0].all_areas).toBe(true);
  });
});
