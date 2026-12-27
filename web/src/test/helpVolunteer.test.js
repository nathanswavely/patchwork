import { describe, it, expect } from 'vitest';
import {
  volunteeringFromPayload, mineFromPayload, withMine,
  volunteerDraft, volunteerBody, volunteerProblem, sameAsk,
  statusWord, standing, answerConfirm, countsAfter, waitingToAskAgain, listingNote, MAX_ANSWER, asksByPerson,
  askAgainOffered, APPROVED_BEFORE_AREAS, peopleCounts,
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

  it('reads closed, the kind name, the listing choice and a declined area\'s wait', () => {
    const entry = mineFromPayload({
      kind_id: 'k1', kind_name: 'Snow', closed: true, visible: false,
      areas: [{ id: 'v', area_id: 'a2', status: 'declined', ask_again_after: '2027-01-16T10:00:00Z' }],
    });
    expect(entry.closed).toBe(true);
    expect(entry.kind_name).toBe('Snow');
    expect(entry.visible).toBe(false);
    expect(entry.areas[0].ask_again_after).toBe('2027-01-16T10:00:00Z');
    const bare = mineFromPayload({ kind_id: 'k1' });
    expect([bare.closed, bare.visible]).toEqual([false, null]);
  });

  it('replaces or removes one kind\'s entry', () => {
    const data = { mine: [mine, { ...mine, kind_id: 'k2' }] };
    expect(withMine(data, 'k1', null).mine.map((m) => m.kind_id)).toEqual(['k2']);
    expect(withMine(data, 'k1', { ...mine, paused: true }).mine.find((m) => m.kind_id === 'k1').paused).toBe(true);
  });
});

describe('the ask', () => {
  it('starts empty, with a slot for every question', () => {
    expect(volunteerDraft(kind, null)).toMatchObject({ area_ids: [], answers: { q1: '', q2: '' } });
  });

  it('starts from what is stored, leaving a declined area unticked', () => {
    expect(volunteerDraft(kind, mine)).toMatchObject({ area_ids: ['a1', 'a3'], answers: { q1: 'Two', q2: '' } });
  });

  it('sends the whole ask: every area ticked in the patch order, every answer, and the listing choice', () => {
    const draft = { area_ids: ['a3', 'a1', 'gone'], answers: { q1: '  Two  ' } };
    expect(volunteerBody(kind, draft, areas, false)).toMatchObject({
      area_ids: ['a1', 'a3'],
      answers: [
        { question_id: 'q1', answer: 'Two' },
        { question_id: 'q2', answer: '' },
      ],
      visible: false,
      ask_again: false,
    });
  });

  it('asks again only when told to', () => {
    expect(volunteerBody(kind, volunteerDraft(kind, null), [], null, true).ask_again).toBe(true);
    expect(volunteerBody(kind, volunteerDraft(kind, null), []).ask_again).toBe(false);
  });

  it('sends visible as null unless a choice is made, and never paused', () => {
    const body = volunteerBody(kind, volunteerDraft(kind, null), areas);
    expect(body.visible).toBeNull();
    expect('paused' in body).toBe(false);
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

  it('counts an approval given before the patch kept areas', () => {
    const before = { areas: [{ id: 'v', area_id: null, status: 'active' }] };
    expect(volunteerProblem(kind, { ...ok, area_ids: [] }, areas, before)).toBe('');
    const waiting = { areas: [{ id: 'v', area_id: null, status: 'pending' }] };
    expect(volunteerProblem(kind, { ...ok, area_ids: [] }, areas, waiting)).toBe('Choose at least one area.');
  });

  it('counts a declined area the ask already holds', () => {
    const allDeclined = { areas: [{ id: 'v', area_id: 'a2', status: 'declined', ask_again_after: '2027-01-16T10:00:00Z' }] };
    expect(volunteerProblem(kind, { ...ok, area_ids: [] }, areas, allDeclined)).toBe('');
  });

  it('holds back a declined area until its wait is over', () => {
    const m = { areas: [
      { area_id: 'a1', status: 'declined', ask_again_after: '2027-01-16T10:00:00Z' },
      { area_id: 'a2', status: 'declined', ask_again_after: '' },
    ] };
    expect(waitingToAskAgain(m, 'a1')).toBe(true);
    expect(waitingToAskAgain(m, 'a2')).toBe(false);
    expect(waitingToAskAgain(m, 'a3')).toBe(false);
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
      { name: 'Southeast', word: 'Approved', again: '' },
      { name: 'West End', word: 'Declined', again: '' },
      { name: 'Cabbage Hill', word: 'Waiting', again: '' },
    ]);
  });

  it('says until when a declined area waits', () => {
    const m = { areas: [{ area_id: 'a2', status: 'declined', ask_again_after: '2027-01-16T10:00:00Z' }] };
    expect(standing(m, areas)[0].again).toBe('Jan 16, 2027');
  });

  it('says an approval given before areas is for no one area', () => {
    const m = { areas: [{ id: 'v', area_id: null, status: 'active' }, { id: 'w', area_id: 'a1', status: 'pending' }] };
    expect(standing(m, areas)).toEqual([
      { name: 'Southeast', word: 'Waiting', again: '' },
      { name: '', word: APPROVED_BEFORE_AREAS, again: '' },
    ]);
    expect(APPROVED_BEFORE_AREAS).toBe('Approved before areas, not for any one area');
    expect(standing({ areas: [{ id: 'v', area_id: null, status: 'active' }] }, [])[0].word).toBe('Approved');
  });

  it('names an area the page does not list by the ask', () => {
    const m = { areas: [{ id: 'w', area_id: 'gone', area_name: 'North', status: 'active' }] };
    expect(standing(m, [])).toEqual([{ name: 'North', word: 'Approved', again: '' }]);
    expect(mineFromPayload({ areas: [{ area_id: 'a1', area_name: 'North' }] }).areas[0].area_name).toBe('North');
  });

  it('offers to ask again only where the patch keeps no areas and the wait is over', () => {
    const declined = (again) => ({ areas: [{ id: 'v', area_id: null, status: 'declined', ask_again_after: again }] });
    expect(askAgainOffered(declined(''), [])).toBe(true);
    expect(askAgainOffered(declined('2027-01-16T10:00:00Z'), [])).toBe(false);
    expect(askAgainOffered(declined(''), areas)).toBe(false);
    expect(askAgainOffered({ areas: [{ id: 'v', area_id: null, status: 'pending' }] }, [])).toBe(false);
    expect(askAgainOffered(null, [])).toBe(false);
  });

  it('has one unnamed row where the patch keeps no areas', () => {
    expect(standing({ areas: [{ id: 'v', area_id: null, status: 'pending' }] }, [])).toEqual([{ name: '', word: 'Waiting', again: '' }]);
  });

  it('says the join sheet\'s three sentences', () => {
    expect(['everyone', 'admins', 'nobody', ''].map(listingNote)).toEqual([
      "On your profile and on this patch's public member list.",
      'On your profile. This patch publishes only its admins.',
      'On your profile. This patch does not publish its member list.',
      'On your profile.',
    ]);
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
      .toEqual({ prompt: 'They stay a member.', confirmLabel: 'End their volunteering' });
    expect(answerConfirm({ status: 'pending', is_member: false }, 'decline')).toBeNull();
  });

  it('names the act on every confirm button, since a phone hides the prompt', () => {
    for (const c of [
      answerConfirm({ is_member: false, status: 'pending' }, 'approve'),
      answerConfirm({ is_member: true, status: 'active' }, 'decline'),
      answerConfirm({ is_member: false, status: 'active' }, 'decline'),
    ]) {
      expect(c.confirmLabel.split(' ').length).toBeGreaterThan(2);
    }
  });

  it('moves the counts', () => {
    const counts = { pending: 2, active: 1 };
    expect(countsAfter(counts, { status: 'pending' }, 'approve')).toEqual({ pending: 1, active: 2 });
    expect(countsAfter(counts, { status: 'pending' }, 'decline')).toEqual({ pending: 1, active: 1 });
    expect(countsAfter(counts, { status: 'active' }, 'decline')).toEqual({ pending: 2, active: 0 });
    expect(countsAfter({}, { status: 'active' }, 'decline')).toEqual({ pending: 0, active: 0 });
  });
});

describe('asksByPerson', () => {
  const row = (id, user, kind, area, extra = {}) => ({
    id, user_id: user, username: user, display_name: user.toUpperCase(),
    kind_id: kind, kind_name: kind, area_name: area, is_member: false, paused: false, answers: [], ...extra,
  });

  it('draws one card per person and kind, in the order sent', () => {
    const cards = asksByPerson([
      row('1', 'ana', 'rides', 'West End'),
      row('2', 'bo', 'rides', 'West End'),
      row('3', 'ana', 'rides', 'Southeast'),
      row('4', 'ana', 'yard', 'Southeast'),
    ]);
    expect(cards.map((c) => [c.username, c.kind_name, c.rows.map((r) => r.id)])).toEqual([
      ['ana', 'rides', ['1', '3']],
      ['bo', 'rides', ['2']],
      ['ana', 'yard', ['4']],
    ]);
  });

  it('carries the person and their answers once', () => {
    const answers = [{ prompt: 'Days?', answer: 'Weekends' }];
    const [card] = asksByPerson([row('1', 'ana', 'rides', 'A', { is_member: true, paused: true, answers })]);
    expect(card).toMatchObject({ display_name: 'ANA', is_member: true, paused: true, answers });
  });

  it("orders a card's rows as the patch orders its areas", () => {
    const rows = [
      { ...row('1', 'ana', 'rides', 'West End'), area_id: 'w' },
      { ...row('2', 'ana', 'rides', 'Southeast'), area_id: 's' },
    ];
    const [card] = asksByPerson(rows, [{ id: 's' }, { id: 'w' }]);
    expect(card.rows.map((r) => r.id)).toEqual(['2', '1']);
  });

  it('is empty for nothing', () => {
    expect(asksByPerson(null)).toEqual([]);
  });
});

describe('peopleCounts', () => {
  it('says the count of people where the server sends one', () => {
    expect(peopleCounts({ pending: 5, active: 2, pending_people: 3, active_people: 1 }))
      .toEqual({ pending: 3, active: 1, exact: true });
  });

  it('falls back to the count of rows until it does', () => {
    expect(peopleCounts({ pending: 5, active: 2 })).toEqual({ pending: 5, active: 2, exact: false });
    expect(peopleCounts(null)).toEqual({ pending: 0, active: 0, exact: false });
  });

  it('takes a zero from the server as a count and not as missing', () => {
    expect(peopleCounts({ pending: 0, active: 4, pending_people: 0, active_people: 2 }).pending).toBe(0);
  });
});
