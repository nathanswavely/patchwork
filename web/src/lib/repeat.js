// How a repeating event repeats, as the form asks it and the event page
// says it (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md).
//
// The server owns the rule and is the authority on what it accepts
// (internal/eventsource/series.go). This file only turns a start date
// into the choices that start allows, and a stored rule into a sentence.

const DAY_IDS = ['su', 'mo', 'tu', 'we', 'th', 'fr', 'sa'];
export const WEEK_ORDER = ['mo', 'tu', 'we', 'th', 'fr', 'sa', 'su'];
export const DAY_NAMES = {
  mo: 'Monday', tu: 'Tuesday', we: 'Wednesday', th: 'Thursday',
  fr: 'Friday', sa: 'Saturday', su: 'Sunday',
};
export const DAY_SHORT = {
  mo: 'Mon', tu: 'Tue', we: 'Wed', th: 'Thu', fr: 'Fri', sa: 'Sat', su: 'Sun',
};
const ORDINAL_WORDS = { 1: 'first', 2: 'second', 3: 'third', 4: 'fourth', '-1': 'last' };

export function ordinal(n) {
  const tens = n % 100;
  if (tens >= 11 && tens <= 13) return `${n}th`;
  return `${n}${{ 1: 'st', 2: 'nd', 3: 'rd' }[n % 10] || 'th'}`;
}

// What a datetime-local value ("2027-01-12T19:00") says about its own
// date. Read off the digits, never through a Date in the browser's zone:
// the box is written in the event's zone, and a Tuesday there is a
// Tuesday whatever the editor's laptop thinks.
export function startParts(inputValue) {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(inputValue || '');
  if (!m) return null;
  const [year, month, day] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const date = new Date(Date.UTC(year, month - 1, day));
  if (date.getUTCDate() !== day) return null;
  const daysInMonth = new Date(Date.UTC(year, month, 0)).getUTCDate();
  return {
    day,
    weekday: DAY_IDS[date.getUTCDay()],
    nth: Math.floor((day - 1) / 7) + 1,
    isLast: day + 7 > daysInMonth,
  };
}

// The choices a start date allows. A date that is the fifth Tuesday is
// only ever "the last Tuesday": there is no fifth one most months.
export function repeatChoices(parts) {
  const choices = [{ id: 'none', label: 'Does not repeat' }];
  if (!parts) return choices;
  const dayName = DAY_NAMES[parts.weekday];
  choices.push({ id: 'weekly', label: 'Weekly' });
  choices.push({ id: 'monthly_date', label: `Monthly on the ${ordinal(parts.day)}` });
  if (parts.nth <= 4) {
    choices.push({ id: 'monthly_weekday', label: `Monthly on the ${ORDINAL_WORDS[parts.nth]} ${dayName}` });
  }
  if (parts.isLast) {
    choices.push({ id: 'monthly_last', label: `Monthly on the last ${dayName}` });
  }
  return choices;
}

// The rule to send, or null for an event that does not repeat. The start
// date's own weekday is always one of a weekly rule's days.
export function buildRepeat({ choice, interval, weekdays, until }, parts) {
  if (!parts || !choice || choice === 'none') return null;
  const rule = { interval: Number(interval) || 1 };
  if (until) rule.until = until;
  if (choice === 'weekly') {
    const days = new Set([...(weekdays || []), parts.weekday]);
    return { ...rule, freq: 'weekly', weekdays: WEEK_ORDER.filter((d) => days.has(d)) };
  }
  if (choice === 'monthly_date') return { ...rule, freq: 'monthly_date' };
  if (choice === 'monthly_last' && parts.isLast) return { ...rule, freq: 'monthly_weekday', ordinal: -1 };
  return { ...rule, freq: 'monthly_weekday', ordinal: parts.nth <= 4 ? parts.nth : -1 };
}

// The form state a stored rule reads back as.
export function repeatState(rule) {
  const state = { choice: 'none', interval: 1, weekdays: [], until: '' };
  if (!rule?.freq) return state;
  state.interval = rule.interval || 1;
  state.until = rule.until || '';
  if (rule.freq === 'weekly') {
    state.choice = 'weekly';
    state.weekdays = [...(rule.weekdays || [])];
  } else if (rule.freq === 'monthly_date') {
    state.choice = 'monthly_date';
  } else {
    state.choice = rule.ordinal === -1 ? 'monthly_last' : 'monthly_weekday';
  }
  return state;
}

function joinDays(days) {
  const names = days.map((d) => DAY_NAMES[d]);
  if (names.length <= 1) return names.join('');
  if (names.length === 2) return names.join(' and ');
  return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
}

// The weekday an instant falls on in a zone, as one of the ids above.
function weekdayIn(iso, tz) {
  try {
    const name = new Intl.DateTimeFormat('en-US', { weekday: 'short', timeZone: tz || undefined })
      .format(new Date(iso));
    return name.slice(0, 2).toLowerCase();
  } catch {
    return '';
  }
}

// "Repeats every week on Tuesday", for the event page. `startsAt` and
// `tz` are the occurrence being looked at, which shares its weekday with
// every other date of a monthly-by-weekday series.
export function describeRepeat(rule, startsAt, tz) {
  if (!rule?.freq) return '';
  const n = rule.interval || 1;
  let text = '';
  if (rule.freq === 'weekly') {
    const every = n === 1 ? 'every week' : `every ${n} weeks`;
    const days = rule.weekdays?.length === 7 ? 'every day' : `on ${joinDays(rule.weekdays || [])}`;
    text = rule.weekdays?.length === 7 && n === 1 ? 'Repeats every day' : `Repeats ${every} ${days}`;
  } else {
    const every = n === 1 ? 'every month' : `every ${n} months`;
    if (rule.freq === 'monthly_date') {
      const day = rule.month_day || 0;
      text = day
        ? `Repeats ${every} on the ${ordinal(day)}${day > 28 ? ', or the last day of a shorter month' : ''}`
        : `Repeats ${every}`;
    } else {
      const dayName = DAY_NAMES[weekdayIn(startsAt, tz)] || 'same weekday';
      text = `Repeats ${every} on the ${ORDINAL_WORDS[rule.ordinal] || 'same'} ${dayName}`;
    }
  }
  if (rule.until) {
    const [y, m, d] = rule.until.split('-').map(Number);
    const last = new Date(Date.UTC(y, m - 1, d)).toLocaleDateString('en-US', {
      month: 'long', day: 'numeric', year: 'numeric', timeZone: 'UTC',
    });
    text += `, until ${last}`;
  }
  return text;
}

// "Repeats weekly", for a row of an events list. A list carries only
// `repeats` ({freq: 'weekly' | 'monthly', interval}), and only on a date
// that still follows a rule a patch wrote
// (docs/adr/2026-12-09-a-list-row-may-say-it-repeats.md), so this says
// how often and never which day: the row's own date already shows that.
// Anything else, an imported event included, says nothing.
export function repeatsLabel(repeats) {
  const n = Number.isInteger(repeats?.interval) && repeats.interval > 1 ? repeats.interval : 1;
  if (repeats?.freq === 'weekly') return n === 1 ? 'Repeats weekly' : `Repeats every ${n} weeks`;
  if (repeats?.freq === 'monthly') return n === 1 ? 'Repeats monthly' : `Repeats every ${n} months`;
  return '';
}
