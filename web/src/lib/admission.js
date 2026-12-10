// Whether an event is a paid one
// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
//
// `admission` on an event is 'paid' or null, and null means nobody said.
// It never means free. Nothing here guesses: an event with no answer shows
// no word, and a value this file does not know (a later release may add
// some) shows none either. There is no price.

const LABELS = { paid: 'Paid' };

// The word a reader sees, or '' when the event does not say.
export function admissionLabel(value) {
  return LABELS[value] || '';
}

// What the form's "Paid event" checkbox sends: ticked is 'paid', unticked
// is null, which takes a stored answer back. Always a key in the body,
// never undefined, because a field left out of a PATCH is a field kept.
export function admissionField(paid) {
  return paid ? 'paid' : null;
}
