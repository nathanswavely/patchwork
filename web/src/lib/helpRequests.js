// What a request for help says and sends
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
//
// The server decides how much of a request each reader holds and which acts
// they may take (`view`, `can`). Nothing here widens that: a field a view
// does not carry is absent, and these helpers say nothing for it.
import { contactFields } from './helpContact.js';
import { formatDay, formatEventDate, formatEventTime } from './datetime.js';

export const MAX_REQUEST_DESCRIPTION = 2000;
export const MAX_REQUEST_ADDRESS = 300;
export const MAX_RECIPIENT_NAME = 100;
export const MAX_RECIPIENT_CONTACT = 200;
export const MAX_DECLINE_MESSAGE = 1000;
export const MAX_HANDS = 20;
export const MAX_DATES = 31;

/** The states a coordinator's list is asked for, in the order shown. */
export const LIST_STATES = ['received', 'open', 'given', 'all'];

const STATE_WORDS = {
  received: 'New',
  open: 'Open',
  given: 'Given',
  confirmed: 'Done',
  declined: 'Declined',
  withdrawn: 'Withdrawn',
};

/** One word for where a request stands. */
export function stateWord(state) {
  return STATE_WORDS[state] || '';
}

/** A list filter's label, with its count where the server sent one. */
export function listLabel(state, counts) {
  if (state === 'all') return 'All';
  return `${stateWord(state)} (${counts?.[state] || 0})`;
}

const DATE_ONLY = /^\d{4}-\d{2}-\d{2}$/;

function oneWhen(value, tz) {
  if (!value) return '';
  if (DATE_ONLY.test(value)) return formatDay(value);
  return `${formatEventDate(value, tz)}, ${formatEventTime(value, tz)}`;
}

/**
 * When the help is wanted, in the patch's zone, or '' where no date was
 * given. A bare date stays a date: it names a day, not an instant.
 */
export function whenWords(request, tz) {
  const from = oneWhen(request?.wanted_at, tz);
  if (!from) return '';
  const until = oneWhen(request?.wanted_until, tz);
  return until ? `${from} to ${until}` : from;
}

/**
 * Who a request is for, as this reader may know it: a name, the patch's own
 * name for a request that is the patch's, or '' in a view that carries no
 * recipient (a volunteer who has not accepted).
 */
export function whoFor(request, patchName = '') {
  if (request?.for_patch) return patchName;
  return request?.recipient?.name || '';
}

/** How many of the places wanted are taken by people who accepted. */
export function placesTaken(request) {
  const helpers = request?.helpers || [];
  return helpers.filter((h) => h.accepted).length;
}

/** The line a list row carries under its title. */
export function rowDetail(request, tz) {
  const parts = [];
  if (request?.area_name) parts.push(request.area_name);
  const when = whenWords(request, tz);
  if (when) parts.push(when);
  return parts.join(' · ');
}

/**
 * A blank draft: one a coordinator takes down ('enter'), or one a member
 * asks for themselves ('ask'), which names nobody.
 */
export function emptyRequest(mode = 'enter') {
  return {
    for: mode === 'ask' ? 'self' : 'person',
    name: '',
    contact: '',
    contact_call: false,
    contact_text: false,
    kind_id: '',
    area_id: '',
    description: '',
    address: '',
    dates: [''],
    hands_wanted: 1,
  };
}

function trimmed(v) {
  return String(v || '').trim();
}

/** The draft's dates that were filled in, in the order entered. */
export function datesOf(draft) {
  return (draft?.dates || []).map(trimmed).filter(Boolean);
}

/** Why a draft cannot be sent, or ''. */
export function requestProblem(draft) {
  if (!draft?.kind_id) return 'Choose a help type.';
  if (draft.for === 'person' && !trimmed(draft.name)) return 'Say who it is for.';
  // The server takes no request for a person nobody can reach.
  if (draft.for === 'person' && !trimmed(draft.contact)) return 'Say how to reach them.';
  if (!trimmed(draft.description)) return draft.for === 'self' ? 'Say what you need.' : 'Say what is needed.';
  const hands = Number(draft.hands_wanted);
  if (!Number.isInteger(hands) || hands < 1 || hands > MAX_HANDS) return `People needed is from 1 to ${MAX_HANDS}.`;
  const dates = datesOf(draft);
  if (new Set(dates).size !== dates.length) return 'A date is listed twice.';
  return '';
}

/**
 * The POST body for a request. One date goes as `wanted_at`; several go as
 * `dates`, which the server makes a request each. A member's own carries
 * `contact` only when they gave one, since leaving it out keeps what they
 * said last time.
 */
export function requestBody(draft) {
  const body = {
    kind_id: draft.kind_id,
    area_id: draft.area_id || null,
    description: trimmed(draft.description),
    address: trimmed(draft.address),
    hands_wanted: Number(draft.hands_wanted) || 1,
  };
  if (draft.for === 'patch') body.for_patch = true;
  else if (draft.for === 'self') {
    if (trimmed(draft.contact)) Object.assign(body, contactFields(draft.contact, draft.contact_call, draft.contact_text));
  } else body.for = { name: trimmed(draft.name), ...contactFields(draft.contact, draft.contact_call, draft.contact_text) };
  const dates = datesOf(draft);
  if (dates.length > 1) body.dates = dates;
  else if (dates.length === 1) body.wanted_at = dates[0];
  return body;
}

/** The requests a create answered with, whether one or one per date. */
export function createdRequests(answer) {
  if (Array.isArray(answer?.requests)) return answer.requests;
  return answer?.id ? [answer] : [];
}

/**
 * The help types a coordinator may take a request down for: the ones that
 * are switched on. Whether members may ask (`asks_from`) does not matter
 * here.
 */
export function kindsToEnter(kinds = []) {
  return kinds.filter((k) => k.active !== false);
}

/**
 * The people on a request and the ones who could be, as one list for the
 * coordinator to tick: those on it first, in the order they were put on.
 */
export function peopleToChoose(request) {
  const on = (request?.helpers || []).map((h) => ({ ...h, on: true }));
  const taken = new Set(on.map((h) => h.user_id));
  const could = (request?.candidates || [])
    .filter((c) => !taken.has(c.user_id))
    .map((c) => ({ ...c, on: false }));
  return [...on, ...could];
}

/** Whether two lists of ids name the same people. */
export function sameIds(a = [], b = []) {
  if (a.length !== b.length) return false;
  const set = new Set(a);
  return b.every((id) => set.has(id));
}

/** What a helper's row says about them. */
export function helperWord(helper) {
  if (helper?.given) return 'Gave it';
  if (helper?.accepted) return 'Accepted';
  return 'Asked';
}

const UNFINISHED = new Set(['received', 'open', 'given']);
const GLIMPSE_ROWS = 3;

/**
 * The few rows a patch's page shows a member from their own requests read
 * (`help/requests/mine`): first what they were asked to help with and have
 * not answered, then what they are helping with, then what they asked for
 * themselves, each only while it is not finished.
 */
export function glimpseOfRequests(mine, tz) {
  const line = (word, item) => {
    const rest = rowDetail(item, tz);
    return rest ? `${word} · ${rest}` : word;
  };
  const rows = [];
  for (const item of mine?.helping || []) {
    if (item.state !== 'open' || item.my_help?.given) continue;
    const accepted = item.my_help?.accepted === true;
    rows.push({
      id: item.id,
      title: item.kind_name,
      detail: line(accepted ? 'You are helping' : 'Waiting for your answer', item),
      rank: accepted ? 1 : 0,
    });
  }
  for (const item of mine?.asked || []) {
    if (!UNFINISHED.has(item.state)) continue;
    rows.push({
      id: item.id,
      title: item.kind_name,
      detail: line(item.state === 'given' ? 'Given, was it done?' : `You asked · ${stateWord(item.state)}`, item),
      rank: item.state === 'given' ? 0 : 2,
    });
  }
  return rows.sort((a, b) => a.rank - b.rank).slice(0, GLIMPSE_ROWS).map(({ rank, ...row }) => row);
}

/** What a member may ask for, from GET nodes/{slug}/help/asking. */
export function askingFromPayload(data) {
  return {
    kinds: Array.isArray(data?.kinds) ? data.kinds : [],
    areas: Array.isArray(data?.areas) ? data.areas : [],
    may_ask: data?.viewer?.may_ask === true,
  };
}
