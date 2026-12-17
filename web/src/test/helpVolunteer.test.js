import { describe, it, expect } from 'vitest';
import {
  volunteeringFromPayload, mineFromPayload, withMine,
  volunteerDraft, volunteerBody, volunteerProblem, sameAsk,
  statusWord, standing, answerConfirm, countsAfter, MAX_ANSWER,
} from '../lib/helpVolunteer.js';

const areas = [{ id: 'a1', name: 'Southeast' }, { id: 'a2', name: 'West End' }, { id: 'a3', name: 'Cabbage Hill' }];

const kind = {
  id: 'k1',
  name: 'Shoveling',
  description: '',
  guidelines_volunteer: '',
  questions: [
    { id: 'q1', prompt: 'Do you have a shovel?', required: true },
    { id: 'q2', prompt: 'Anything else?', required: false },
  ],
};

const mine = {
  kind_id: 'k1',
  paused: false,
  areas: [
    { id: 'va1', area_id: 'a1', status: 'active' },
    { id: 'va2', area_id: 'a2', status: 'declined' },
    { id: 'va3', area_id: 'a3', status: 'pending' },
  ],
  answers: [{ question_id: 'q1', prompt: 'Do you have a shovel?', answer: 'Two' }],
};

describe('the payload', () => {
  it('makes every list an array and every flag a boolean', () => {
    const data = volunteeringFromPayload({ kinds: null, viewer: { coordinates: 'yes' } });
    expect(data).toEqual({
      kinds: [],
      areas: [],
      mine: [],
      viewer: { signed_in: false, member: false, banned: false, coordinates: false },
    });
    expect(volunteeringFromPayload(undefined).viewer.coordinates).toBe(false);
  });

  it('reads coordinates only when it is true', () => {
    expect(volunteeringFromPayload({ viewer: { coordinates: true } }).viewer.coordinates).toBe(true);
  });

  it('keeps a null area for a patch with no areas', () => {
    const entry = mineFromPayload({ kind_id: 'k1', areas: [{ id: 'v', area_id: null, status: 'active' }] });
    expect(entry.areas[0].area_id).toBeNull();
    expect(entry.answers).toEqual([]);
  });

  it('replaces or removes one kind\'s entry', () => {
    const data = { mine: [mine, { ...mine, kind_id: 'k2' }] };
    expect(withMine(data, 'k1', null).mine.map((m) => m.kind_id)).toEqual(['k2']);
    expect(withMine(data, 'k1', { ...mine, paused: true }).mine.find((m) => m.kind_id === 'k1').paused).toBe(true);
  });
});

describe('the ask', () => {
  it('starts empty, with a slot for every question', () => {
    expect(volunteerDraft(kind, null)).toEqual({ area_ids: [], answers: { q1: '', q2: '' } });
  });

  it('starts from what is stored, leaving a declined area unticked', () => {
    expect(volunteerDraft(kind, mine)).toEqual({ area_ids: ['a1', 'a3'], answers: { q1: 'Two', q2: '' } });
  });

  it('sends the whole ask: every area ticked in the patch order, every answer, and paused', () => {
    const draft = { area_ids: ['a3', 'a1', 'gone'], answers: { q1: '  Two  ' } };
    expect(volunteerBody(kind, draft, areas, true)).toEqual({
      area_ids: ['a1', 'a3'],
      answers: [
        { question_id: 'q1', answer: 'Two' },
        { question_id: 'q2', answer: '' },
      ],
      paused: true,
    });
  });

  it('sends paused as false unless it is true', () => {
    expect(volunteerBody(kind, volunteerDraft(kind, null), areas).paused).toBe(false);
  });

  it('sends no areas where the patch keeps none', () => {
    expect(volunteerBody(kind, { area_ids: ['a1'], answers: {} }, []).area_ids).toEqual([]);
  });
});

describe('what stops an ask', () => {
  const ok = { area_ids: ['a1'], answers: { q1: 'Yes', q2: '' } };

  it('lets a whole ask through', () => {
    expect(volunteerProblem(kind, ok, areas)).toBe('');
  });

  it('needs an area where the patch keeps areas, and none where it does not', () => {
    expect(volunteerProblem(kind, { ...ok, area_ids: [] }, areas)).toBe('Choose at least one area.');
    expect(volunteerProblem(kind, { ...ok, area_ids: [] }, [])).toBe('');
  });

  it('needs an answer to a required question', () => {
    expect(volunteerProblem(kind, { ...ok, answers: { q1: '   ' } }, areas)).toBe('Answer the required questions.');
  });

  it('holds answers to the limit, counted as a person counts', () => {
    expect(volunteerProblem(kind, { ...ok, answers: { q1: 'x'.repeat(MAX_ANSWER) } }, areas)).toBe('');
    expect(volunteerProblem(kind, { ...ok, answers: { q1: '❄'.repeat(MAX_ANSWER) } }, areas)).toBe('');
    expect(volunteerProblem(kind, { ...ok, answers: { q2: 'x'.repeat(MAX_ANSWER + 1), q1: 'y' } }, areas))
      .toBe(`Answers can be up to ${MAX_ANSWER} characters.`);
  });

  it('says whether the form differs from what is stored', () => {
    expect(sameAsk(kind, volunteerDraft(kind, mine), mine, areas)).toBe(true);
    expect(sameAsk(kind, { ...volunteerDraft(kind, mine), area_ids: ['a1', 'a2', 'a3'] }, mine, areas)).toBe(false);
    expect(sameAsk(kind, { area_ids: ['a1', 'a3'], answers: { q1: 'Three' } }, mine, areas)).toBe(false);
  });
});

describe('where an ask stands', () => {
  it('says each status in a word', () => {
    expect(['pending', 'active', 'declined'].map(statusWord)).toEqual(['Waiting', 'Approved', 'Declined']);
  });

  it('lists each area in the patch order', () => {
    expect(standing(mine, areas)).toEqual([
      { name: 'Southeast', word: 'Approved' },
      { name: 'West End', word: 'Declined' },
      { name: 'Cabbage Hill', word: 'Waiting' },
    ]);
  });

  it('has one unnamed row where the patch keeps no areas', () => {
    expect(standing({ areas: [{ id: 'v', area_id: null, status: 'pending' }] }, [])).toEqual([{ name: '', word: 'Waiting' }]);
  });
});

describe('answering a volunteer', () => {
  it('asks first before a yes makes somebody a member', () => {
    expect(answerConfirm({ is_member: false, status: 'pending' }, 'approve'))
      .toEqual({ prompt: 'This makes them a member.', confirmLabel: 'Make them a member' });
    expect(answerConfirm({ is_member: true, status: 'pending' }, 'approve')).toBeNull();
  });

  it('asks first before a no ends an approval, and not for a waiting row', () => {
    expect(answerConfirm({ status: 'active', is_member: true }, 'decline'))
      .toEqual({ prompt: 'This ends their approval.', confirmLabel: 'End it' });
    expect(answerConfirm({ status: 'pending', is_member: false }, 'decline')).toBeNull();
  });

  it('moves the counts', () => {
    const counts = { pending: 2, active: 1 };
    expect(countsAfter(counts, { status: 'pending' }, 'approve')).toEqual({ pending: 1, active: 2 });
    expect(countsAfter(counts, { status: 'pending' }, 'decline')).toEqual({ pending: 1, active: 1 });
    expect(countsAfter(counts, { status: 'active' }, 'decline')).toEqual({ pending: 2, active: 0 });
    expect(countsAfter({}, { status: 'active' }, 'decline')).toEqual({ pending: 0, active: 0 });
  });
});
