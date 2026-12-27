// How a person in Lend a hand says to reach them
// (docs/adr/2026-12-27-a-volunteer-says-how-to-reach-them.md): one line of
// free text, and beside a phone number whether they take a call, a text or
// both. Pure, so the rules are tested as written.

export const MAX_CONTACT = 200;

function trimmed(v) {
  return String(v || '').trim();
}

/**
 * Whether the line reads as a phone number: seven digits or more and no @.
 * Only this decides whether the call and text boxes are offered; the server
 * stores what it is sent.
 */
export function looksLikePhone(value) {
  const text = trimmed(value);
  if (!text || text.includes('@')) return false;
  return (text.match(/\d/g) || []).length >= 7;
}

/**
 * The three fields a write carries. What was ticked travels only beside a
 * phone number, so a line changed to an email takes its boxes with it.
 */
export function contactFields(value, call, text) {
  const contact = trimmed(value);
  const phone = looksLikePhone(contact);
  return { contact, contact_call: phone && call === true, contact_text: phone && text === true };
}

/** What the person ticked, in words, or '' where they did not say. */
export function preferenceWords(call, text) {
  if (call && text) return 'Call or text';
  if (call) return 'Prefers a call';
  if (text) return 'Prefers a text';
  return '';
}

/** A contact line with what was ticked beside it, for one line of a page. */
export function contactLine(person) {
  const contact = trimmed(person?.contact);
  if (!contact) return '';
  const words = preferenceWords(person?.contact_call === true, person?.contact_text === true);
  return words ? `${contact} · ${words}` : contact;
}
