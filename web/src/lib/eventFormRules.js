import { getSubmissionsEnabled } from '../stores/quilt.svelte.js';

// Why a suggestion would be refused, in the words the server would use.
// A patch that will not take one is shown and refused with the reason
// rather than hidden (CONTEXT.md "Patch picker") — absence would read as
// "not on this quilt".
export function refusalFor(node) {
  if (!getSubmissionsEnabled()) return 'not taking suggestions';
  if (node.status === 'active' && !node.accept_event_suggestions) {
    return 'not taking suggestions';
  }
  return '';
}

// The part of a rule that decides which days it lands on. The time of
// day and the last date are left out: changing either keeps every date
// that is still wanted.
export function daysOf(rule, start) {
  if (!rule) return '';
  return JSON.stringify([rule.freq, rule.interval || 1, rule.weekdays || [], rule.ordinal || 0, (start || '').slice(0, 10)]);
}
