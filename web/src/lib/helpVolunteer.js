// What "Lend a hand" sends and shows
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decision 4): a person asks to volunteer for a kind of help, names their
// areas and answers that kind's questions, and a coordinator of each named
// area answers for it.
//
// Pure, so the shape of the ask and its limits are tested as written. The
// server stays the authority; every limit here is one it enforces.

import { formatDay } from './datetime.js';
import { contactFields } from './helpContact.js';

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

/**
 * One `mine` entry, as the GET lists it and as the PUT and the pause answer.
 * `closed` is an ask for a kind that no longer takes them: it can only be
 * stepped back from. `visible` is the listing choice, null if never stated.
 */
export function mineFromPayload(entry) {
  return {
    kind_id: entry?.kind_id || '',
    kind_name: entry?.kind_name || '',
    closed: entry?.closed === true,
    paused: entry?.paused === true,
    visible: typeof entry?.visible === 'boolean' ? entry.visible : null,
    contact: entry?.contact || '',
    contact_call: entry?.contact_call === true,
    contact_text: entry?.contact_text === true,
    areas: list(entry?.areas).map((a) => ({
      id: a?.id || '',
      area_id: a?.area_id ?? null,
      area_name: a?.area_name || '',
      status: a?.status || 'pending',
      ask_again_after: a?.ask_again_after || '',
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
 * What the card's form edits: the areas ticked, an answer per question, and
 * how to reach the person.
 *
 * A declined area starts unticked. The server keeps it declined whether it
 * is named or not, and naming it again once its wait is over puts it back
 * in front of a coordinator, which is the person's to choose by ticking it.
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
    contact: mine?.contact || '',
    contact_call: mine?.contact_call === true,
    contact_text: mine?.contact_text === true,
  };
}

/**
 * PUT nodes/{slug}/help/kinds/{id}/volunteer: the whole ask, every time.
 * Every area ticked that the patch still keeps, in the patch's order; an
 * answer for every question the kind asks, empty included; how to reach the
 * person, empty to clear it (contactFields); `visible`, the
 * listing choice for the membership a yes would make, or null to keep what
 * is stored; and `ask_again`, which only a patch that keeps no areas reads:
 * every save there names the ask's one row, so a declined row waits again
 * only when the person says so (askAgainOffered). Pausing is its own
 * request and never rides on this one.
 */
export function volunteerBody(kind, draft, areas = [], visible = null, askAgain = false) {
  const ticked = new Set(draft?.area_ids || []);
  return {
    area_ids: (areas || []).filter((a) => ticked.has(a.id)).map((a) => a.id),
    answers: (kind?.questions || []).map((q) => ({
      question_id: q.id,
      answer: String(draft?.answers?.[q.id] ?? '').trim(),
    })),
    ...contactFields(draft?.contact, draft?.contact_call, draft?.contact_text),
    visible: typeof visible === 'boolean' ? visible : null,
    ask_again: askAgain === true,
  };
}

/** Whether an area of the ask is declined and may not be asked for yet. */
export function waitingToAskAgain(mine, areaId) {
  const row = (mine?.areas || []).find((a) => a.area_id === areaId);
  return row?.status === 'declined' && !!row.ask_again_after;
}

/**
 * Whether a patch that keeps no areas should offer to ask again: the ask's
 * one row is declined and its wait is over.
 */
export function askAgainOffered(mine, areas = []) {
  if ((areas || []).length > 0) return false;
  const row = (mine?.areas || []).find((a) => a.area_id === null);
  return row?.status === 'declined' && !row.ask_again_after;
}

/** An approval given before the patch kept areas, which the server keeps. */
function approvedBeforeAreas(row, areas) {
  return (areas || []).length > 0 && row.area_id === null && row.status === 'active';
}

/**
 * Why this ask cannot be sent, or ''. A declined area the ask already holds
 * counts toward the one area it needs, and so does an approval given before
 * the patch kept areas: the server keeps both either way.
 */
export function volunteerProblem(kind, draft, areas = [], mine = null) {
  const body = volunteerBody(kind, draft, areas);
  const kept = (mine?.areas || []).some((a) => a.status === 'declined' || approvedBeforeAreas(a, areas));
  if ((areas || []).length > 0 && body.area_ids.length === 0 && !kept) return 'Choose at least one area.';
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
    return JSON.stringify({
      area_ids: body.area_ids,
      answers: body.answers,
      contact: [body.contact, body.contact_call, body.contact_text],
    });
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
 * A patch that keeps no areas has one row with no name. A declined area
 * that may not be asked for yet says until when. An approval given before
 * the patch kept areas is one line that says so, and that it is for no one
 * area in particular, which is how the server reads it.
 */
export const APPROVED_BEFORE_AREAS = 'Approved before areas, not for any one area';

export function standing(mine, areas = []) {
  const rows = mine?.areas || [];
  const byArea = new Map(rows.map((r) => [r.area_id, r]));
  const row = (name, r) => ({
    name,
    word: approvedBeforeAreas(r, areas) ? APPROVED_BEFORE_AREAS : statusWord(r.status),
    again: r.status === 'declined' && r.ask_again_after ? formatDay(r.ask_again_after) : '',
  });
  const named = (areas || []).filter((a) => byArea.has(a.id)).map((a) => row(a.name, byArea.get(a.id)));
  // An area the page does not list (a kind that takes no asks publishes no
  // areas) is still named by the ask itself.
  const listed = new Set((areas || []).map((a) => a.id));
  const elsewhere = rows.filter((r) => r.area_id !== null && !listed.has(r.area_id) && r.area_name)
    .map((r) => row(r.area_name, r));
  const unnamed = rows.filter((r) => r.area_id === null).map((r) => row('', r));
  return [...named, ...elsewhere, ...unnamed];
}

/**
 * The join sheet's note beside its listing choice (JoinSheet.svelte), the
 * same three sentences, for the patch's public member list setting.
 */
export function listingNote(publicMemberList) {
  if (publicMemberList === 'everyone') return "On your profile and on this patch's public member list.";
  if (publicMemberList === 'admins') return 'On your profile. This patch publishes only its admins.';
  if (publicMemberList === 'nobody') return 'On your profile. This patch does not publish its member list.';
  return 'On your profile.';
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
    return {
      prompt: item?.is_member ? 'They stay a member.' : 'This ends their approval.',
      confirmLabel: 'End their volunteering',
    };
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

/**
 * How many people a list's counts speak of. The server counts one row per
 * area a person asked for; where it also sends a count of people
 * (`pending_people`, `active_people`) that is the number to say, since a
 * card is a person. Until it does, the row count stands in.
 */
export function peopleCounts(counts) {
  const n = (people, rows) => (Number.isInteger(people) ? people : rows || 0);
  return {
    pending: n(counts?.pending_people, counts?.pending),
    active: n(counts?.active_people, counts?.active),
    exact: Number.isInteger(counts?.pending_people) && Number.isInteger(counts?.active_people),
  };
}

/**
 * The coordinators' rows as one card per person and kind of help, in the
 * order the server sent them: the person and their answers once, and each
 * area they asked for as a row of its own to be answered, in the patch's
 * order of areas. The list is paged
 * a row at a time, so a card may gain rows when more are read.
 */
export function asksByPerson(items, areas = []) {
  // A card's rows follow the patch's own order of areas, not the order asked.
  const place = new Map((areas || []).map((area, i) => [area.id, i]));
  const at = (item) => (place.has(item.area_id) ? place.get(item.area_id) : place.size);
  const cards = [];
  const byKey = new Map();
  for (const item of items || []) {
    const key = `${item.user_id}|${item.kind_id}`;
    let card = byKey.get(key);
    if (!card) {
      card = {
        key,
        user_id: item.user_id,
        username: item.username,
        display_name: item.display_name,
        kind_name: item.kind_name,
        is_member: item.is_member === true,
        paused: item.paused === true,
        kind_closed: item.kind_closed === true,
        contact: item.contact || '',
        contact_call: item.contact_call === true,
        contact_text: item.contact_text === true,
        answers: item.answers || [],
        rows: [],
      };
      byKey.set(key, card);
      cards.push(card);
    }
    card.rows.push(item);
  }
  for (const card of cards) card.rows.sort((x, y) => at(x) - at(y));
  return cards;
}
