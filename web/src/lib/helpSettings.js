// What Patch Settings sends about help
// (docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md,
// decisions 2, 3, 5 and 8): a patch's areas, its kinds of help, each kind's
// guidelines and questions, and each kind's coordinators.
//
// Pure, so the limits and the shape of each body can be tested as written.
// The server stays the authority: every limit here is one it enforces, said
// early so a person is told before a save is refused.

export const MAX_AREAS = 40;
export const MAX_AREA_NAME = 60;
export const MAX_KINDS = 12;
export const MAX_KIND_NAME = 60;
export const MAX_KIND_DESCRIPTION = 500;
export const MAX_GUIDELINES = 4000;
export const MAX_QUESTIONS = 5;
export const MAX_QUESTION_PROMPT = 200;
export const MAX_COORDINATORS = 30;

// The last entry a person choosing an area is shown. Never a row an admin
// edits, and never a name an area may take.
export const NOT_SURE = 'Not sure';

function fold(text) {
  return String(text || '').trim().toLowerCase();
}

// Characters as a person counts them, which is how the limits are stated.
function lengthOf(text) {
  return Array.from(String(text || '')).length;
}

/** The GET, with every list an array whatever arrived. */
export function helpFromPayload(data) {
  return {
    can_manage: data?.can_manage === true,
    areas: Array.isArray(data?.areas) ? data.areas : [],
    kinds: (Array.isArray(data?.kinds) ? data.kinds : []).map(kindFromPayload),
  };
}

export function kindFromPayload(kind) {
  return {
    id: kind?.id || '',
    name: kind?.name || '',
    description: kind?.description || '',
    active: kind?.active !== false,
    volunteers_ask: kind?.volunteers_ask === true,
    asks_from: kind?.asks_from === 'members' ? 'members' : 'nobody',
    guidelines_ask: kind?.guidelines_ask || '',
    guidelines_volunteer: kind?.guidelines_volunteer || '',
    questions: Array.isArray(kind?.questions) ? kind.questions : [],
    coordinators: Array.isArray(kind?.coordinators) ? kind.coordinators : [],
  };
}

// ---- Areas -----------------------------------------------------------

/** PUT nodes/{slug}/help/areas: the whole list, in order. */
export function areasBody(list) {
  return {
    areas: (list || []).map((area) => ({ id: area.id || '', name: String(area.name || '').trim() })),
  };
}

/** Why this list cannot be saved, or '' when it can. */
export function areasProblem(list) {
  const areas = areasBody(list).areas;
  if (areas.length > MAX_AREAS) return `Up to ${MAX_AREAS} areas.`;
  const seen = new Set();
  for (const area of areas) {
    if (!area.name) return 'Every area needs a name.';
    if (lengthOf(area.name) > MAX_AREA_NAME) return `Area names can be up to ${MAX_AREA_NAME} characters.`;
    if (fold(area.name) === fold(NOT_SURE)) return `"${NOT_SURE}" is already on every list.`;
    if (seen.has(fold(area.name))) return `Two areas are named ${area.name}.`;
    seen.add(fold(area.name));
  }
  return '';
}

export function sameAreas(a, b) {
  return JSON.stringify(areasBody(a)) === JSON.stringify(areasBody(b));
}

// ---- Kinds of help ---------------------------------------------------

/** What the kind form edits, as a copy it can change freely. */
export function kindDraft(kind) {
  return {
    name: kind?.name || '',
    description: kind?.description || '',
    guidelines_ask: kind?.guidelines_ask || '',
    guidelines_volunteer: kind?.guidelines_volunteer || '',
    questions: (kind?.questions || []).map((q) => ({
      id: q.id || '',
      prompt: q.prompt || '',
      required: q.required === true,
    })),
  };
}

/** POST nodes/{slug}/help/kinds. */
export function newKindBody(draft) {
  return {
    name: String(draft?.name || '').trim(),
    description: String(draft?.description || '').trim(),
  };
}

/**
 * PATCH nodes/{slug}/help/kinds/{id}, from the kind form.
 *
 * Every field the kind carries goes back, its two switches included as they
 * stand, so a save says the whole of what the form showed and nothing is
 * left to a default.
 */
export function kindBody(draft, active, volunteersAsk) {
  return {
    name: String(draft?.name || '').trim(),
    description: String(draft?.description || '').trim(),
    active: active !== false,
    volunteers_ask: volunteersAsk === true,
    guidelines_ask: String(draft?.guidelines_ask || '').trim(),
    guidelines_volunteer: String(draft?.guidelines_volunteer || '').trim(),
    questions: (draft?.questions || []).map((q) => ({
      id: q.id || '',
      prompt: String(q.prompt || '').trim(),
      required: q.required === true,
    })),
  };
}

/**
 * Why a kind's name cannot be used, or ''. `others` are the patch's other
 * kinds, since a name is used once in a patch.
 */
export function kindNameProblem(name, others = []) {
  const trimmed = String(name || '').trim();
  if (!trimmed) return 'A help type needs a name.';
  if (lengthOf(trimmed) > MAX_KIND_NAME) return `The name is at most ${MAX_KIND_NAME} characters.`;
  if (others.some((k) => fold(k.name) === fold(trimmed))) return `${trimmed} already exists.`;
  return '';
}

/** Why the kind form cannot be saved, or ''. */
export function kindProblem(draft, others = []) {
  const body = kindBody(draft, true);
  const name = kindNameProblem(body.name, others);
  if (name) return name;
  if (lengthOf(body.description) > MAX_KIND_DESCRIPTION) return `The description is at most ${MAX_KIND_DESCRIPTION} characters.`;
  if (lengthOf(body.guidelines_ask) > MAX_GUIDELINES || lengthOf(body.guidelines_volunteer) > MAX_GUIDELINES) {
    return `Guidelines can be up to ${MAX_GUIDELINES} characters each.`;
  }
  if (body.questions.length > MAX_QUESTIONS) return `Up to ${MAX_QUESTIONS} questions.`;
  for (const q of body.questions) {
    if (!q.prompt) return 'Every question needs text.';
    if (lengthOf(q.prompt) > MAX_QUESTION_PROMPT) return `A question is at most ${MAX_QUESTION_PROMPT} characters.`;
  }
  return '';
}

export function sameKind(draft, kind) {
  return JSON.stringify(kindBody(draft, true)) === JSON.stringify(kindBody(kindDraft(kind), true));
}

// ---- Coordinators ----------------------------------------------------

/** A kind's coordinators as rows the picker can change freely. */
export function coordinatorRows(kind) {
  return (kind?.coordinators || []).map((c) => ({
    user_id: c.user_id,
    username: c.username || '',
    display_name: c.display_name || '',
    all_areas: c.all_areas !== false,
    area_ids: Array.isArray(c.area_ids) ? c.area_ids.slice() : [],
  }));
}

/**
 * PUT nodes/{slug}/help/kinds/{id}/coordinators: the whole set.
 *
 * A grant that covers every area names none. One that names areas names
 * only areas the patch still keeps, and in a patch that keeps no areas
 * there is nothing to name, so every grant covers everything.
 */
export function coordinatorsBody(rows, areas = []) {
  const kept = new Set((areas || []).map((a) => a.id));
  return {
    coordinators: (rows || []).map((row) => {
      const everywhere = kept.size === 0 || row.all_areas !== false;
      return {
        user_id: row.user_id,
        all_areas: everywhere,
        area_ids: everywhere ? [] : (row.area_ids || []).filter((id) => kept.has(id)),
      };
    }),
  };
}

/** Why this set cannot be saved, or ''. */
export function coordinatorsProblem(rows, areas = []) {
  const body = coordinatorsBody(rows, areas).coordinators;
  if (body.length > MAX_COORDINATORS) return `Up to ${MAX_COORDINATORS} coordinators.`;
  for (let i = 0; i < body.length; i++) {
    if (!body[i].all_areas && body[i].area_ids.length === 0) {
      const who = rows[i].display_name || rows[i].username || 'each coordinator';
      return `Choose at least one area for ${who}, or Every area.`;
    }
  }
  return '';
}

/**
 * Whether saving would change anything. Held against what is stored and
 * not against what would be sent for it: removing an area can leave a
 * stored grant naming none, and that one has to be offered for saving
 * though nobody has touched it here.
 */
export function sameCoordinators(rows, kind, areas = []) {
  const plain = (list) => JSON.stringify(list.map((c) => ({
    user_id: c.user_id,
    all_areas: c.all_areas !== false,
    area_ids: c.all_areas !== false ? [] : (c.area_ids || []).slice().sort(),
  })));
  return plain(coordinatorsBody(rows, areas).coordinators) === plain(kind?.coordinators || []);
}

/**
 * The coordinators whose stored grant covers nothing: it named areas, and
 * the patch keeps none of them any more.
 */
export function coveringNothing(kind, areas = []) {
  const kept = new Set((areas || []).map((a) => a.id));
  return (kind?.coordinators || []).filter(
    (c) => c.all_areas === false && !(c.area_ids || []).some((id) => kept.has(id)),
  );
}
