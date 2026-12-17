// What "Lend a hand" sends and shows
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4): a person asks to volunteer for a kind of help, names their
// areas and answers that kind's questions, and a coordinator of each named
// area answers for it.
//
// Pure, so the shape of the ask and its limits are tested as written. The
// server stays the authority; every limit here is one it enforces.

export const MAX_ANSWER = 1000;

// Characters as a person counts them, which is how the limit is stated.
function lengthOf(text) {
  return Array.from(String(text || '')).length;
}

const list = (value) => (Array.isArray(value) ? value : []);

/** GET nodes/{slug}/help/volunteering, with every list an array. */
export function volunteeringFromPayload(data) {
  const viewer = data?.viewer || {};
  return {
    kinds: list(data?.kinds).map((kind) => ({
      id: kind?.id || '',
      name: kind?.name || '',
      description: kind?.description || '',
      guidelines_volunteer: kind?.guidelines_volunteer || '',
      questions: list(kind?.questions).map((q) => ({
        id: q?.id || '',
        prompt: q?.prompt || '',
        required: q?.required === true,
      })),
    })),
    areas: list(data?.areas).map((a) => ({ id: a?.id || '', name: a?.name || '' })),
    mine: list(data?.mine).map(mineFromPayload),
    viewer: {
      signed_in: viewer.signed_in === true,
      member: viewer.member === true,
      banned: viewer.banned === true,
      coordinates: viewer.coordinates === true,
    },
  };
}

/** One `mine` entry, as the GET lists it and as the PUT answers. */
export function mineFromPayload(entry) {
  return {
    kind_id: entry?.kind_id || '',
    paused: entry?.paused === true,
    areas: list(entry?.areas).map((a) => ({
      id: a?.id || '',
      area_id: a?.area_id ?? null,
      status: a?.status || 'pending',
    })),
    answers: list(entry?.answers).map((a) => ({
      question_id: a?.question_id || '',
      prompt: a?.prompt || '',
      answer: a?.answer || '',
    })),
  };
}

/** The volunteering data with one kind's entry replaced, or removed by null. */
export function withMine(data, kindId, entry) {
  const others = data.mine.filter((m) => m.kind_id !== kindId);
  return { ...data, mine: entry ? [...others, entry] : others };
}

/**
 * What the card's form edits: the areas ticked and an answer per question.
 *
 * A declined area starts unticked. The PUT names the whole ask, and naming
 * a declined area again puts it back in front of a coordinator, which is
 * the person's to choose by ticking it and never a side effect of a save.
 */
export function volunteerDraft(kind, mine) {
  const answers = {};
  for (const q of kind?.questions || []) answers[q.id] = '';
  for (const a of mine?.answers || []) {
    if (a.question_id in answers) answers[a.question_id] = a.answer;
  }
  return {
    area_ids: (mine?.areas || [])
      .filter((a) => a.area_id && a.status !== 'declined')
      .map((a) => a.area_id),
    answers,
  };
}

/**
 * PUT nodes/{slug}/help/kinds/{id}/volunteer: the whole ask, every time.
 * Every area ticked that the patch still keeps, in the patch's order; an
 * answer for every question the kind asks, empty included; and `paused`.
 */
export function volunteerBody(kind, draft, areas = [], paused = false) {
  const ticked = new Set(draft?.area_ids || []);
  return {
    area_ids: (areas || []).filter((a) => ticked.has(a.id)).map((a) => a.id),
    answers: (kind?.questions || []).map((q) => ({
      question_id: q.id,
      answer: String(draft?.answers?.[q.id] ?? '').trim(),
    })),
    paused: paused === true,
  };
}

/** Why this ask cannot be sent, or ''. */
export function volunteerProblem(kind, draft, areas = []) {
  const body = volunteerBody(kind, draft, areas);
  if ((areas || []).length > 0 && body.area_ids.length === 0) return 'Choose at least one area.';
  const questions = kind?.questions || [];
  for (let i = 0; i < questions.length; i++) {
    const answer = body.answers[i].answer;
    if (questions[i].required && !answer) return 'Answer the required questions.';
    if (lengthOf(answer) > MAX_ANSWER) return `Answers can be up to ${MAX_ANSWER} characters.`;
  }
  return '';
}

/** Whether the form says something the stored ask does not. */
export function sameAsk(kind, draft, mine, areas = []) {
  const plain = (d) => {
    const body = volunteerBody(kind, d, areas);
    return JSON.stringify({ area_ids: body.area_ids, answers: body.answers });
  };
  return plain(draft) === plain(volunteerDraft(kind, mine));
}

const STATUS_WORDS = { pending: 'Waiting', active: 'Approved', declined: 'Declined' };

/** A volunteer-area status in a word. */
export function statusWord(status) {
  return STATUS_WORDS[status] || STATUS_WORDS.pending;
}

/**
 * Where the person's ask stands, one row per area, in the patch's order.
 * A patch that keeps no areas has one row with no name.
 */
export function standing(mine, areas = []) {
  const rows = mine?.areas || [];
  const byArea = new Map(rows.map((r) => [r.area_id, r]));
  const named = (areas || [])
    .filter((a) => byArea.has(a.id))
    .map((a) => ({ name: a.name, word: statusWord(byArea.get(a.id).status) }));
  const unnamed = rows.filter((r) => r.area_id === null).map((r) => ({ name: '', word: statusWord(r.status) }));
  return [...named, ...unnamed];
}

/**
 * What an answer's button asks before it is sent, or null to send at once.
 * A yes to somebody who is not a member makes them one; a no to somebody
 * approved ends what they were doing. A no to an ask that is waiting is
 * neither, and they may ask again. The confirm button says the act itself,
 * because on a phone the prompt beside it is read aloud and not shown.
 */
export function answerConfirm(item, answer) {
  if (answer === 'approve' && !item?.is_member) {
    return { prompt: 'This makes them a member.', confirmLabel: 'Make them a member' };
  }
  if (answer === 'decline' && item?.status === 'active') {
    return { prompt: 'This ends their approval.', confirmLabel: 'End it' };
  }
  return null;
}

/** The counts after one row was answered. */
export function countsAfter(counts, item, answer) {
  const next = { pending: counts?.pending || 0, active: counts?.active || 0 };
  if (item?.status === 'pending') {
    next.pending = Math.max(0, next.pending - 1);
    if (answer === 'approve') next.active += 1;
  } else if (item?.status === 'active' && answer === 'decline') {
    next.active = Math.max(0, next.active - 1);
  }
  return next;
}
