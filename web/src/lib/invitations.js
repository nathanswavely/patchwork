import { formatDay } from './datetime.js';

/**
 * The line under an outstanding invitation on the admins' lists (F-044,
 * F-048): who asked, and when. Shared by the Members tab and Roles and
 * requests so the two say the same thing about the same row.
 *
 * `invited_by` is blank for an invitation made before the inviter was
 * recorded; that row says only when.
 *
 * @param {{ invited_at?: string, invited_by?: { display_name?: string, username?: string } }} person
 * @returns {string}
 */
export function invitationNote(person) {
  const by = person?.invited_by?.display_name || person?.invited_by?.username || '';
  const when = formatDay(person?.invited_at || '');
  if (by && when) return `Invited by ${by}, ${when}`;
  if (by) return `Invited by ${by}`;
  return when ? `Invited ${when}` : 'Invited';
}

/**
 * The addresses in the email tab's box
 * (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md): one per line, or
 * separated by commas, semicolons or spaces, which is how a list pasted out
 * of a mail client arrives. Blank entries go; duplicates are sent once.
 *
 * @param {string} text
 * @returns {string[]}
 */
export function parseInviteEmails(text) {
  const seen = new Set();
  const out = [];
  for (const raw of String(text || '').split(/[\s,;]+/)) {
    const email = raw.trim().toLowerCase();
    if (!email || seen.has(email)) continue;
    seen.add(email);
    out.push(email);
  }
  return out;
}

/** How many addresses one press of Send may carry; the server's own cap. */
export const MAX_INVITE_EMAILS = 10;

/**
 * The full address of a patch's invite link, from the path the server
 * sends. Always this quilt's own origin: the short domain redirects slugs
 * and knows nothing about a token.
 *
 * @param {{ path?: string } | null} link
 * @param {string} origin
 * @returns {string}
 */
export function inviteLinkUrl(link, origin) {
  return link?.path ? `${origin}${link.path}` : '';
}

/**
 * What a live invite link says about itself on the admins' lists: when it
 * stops, and how many people have joined by it.
 *
 * @param {{ expires_at?: string, use_count?: number } | null} link
 * @returns {string}
 */
export function inviteLinkNote(link) {
  if (!link) return '';
  const until = formatDay(link.expires_at || '');
  const n = link.use_count || 0;
  const joined = n === 0 ? 'Nobody has joined by it yet' : n === 1 ? '1 person has joined by it' : `${n} people have joined by it`;
  return until ? `On until ${until}. ${joined}.` : `${joined}.`;
}

/**
 * The line under an emailed invitation nobody has used yet.
 *
 * @param {{ sent_at?: string, invited_by?: { display_name?: string, username?: string } }} row
 * @returns {string}
 */
export function emailInviteNote(row) {
  const by = row?.invited_by?.display_name || row?.invited_by?.username || '';
  const when = formatDay(row?.sent_at || '');
  if (by && when) return `Emailed by ${by}, ${when}`;
  if (by) return `Emailed by ${by}`;
  return when ? `Emailed ${when}` : 'Emailed';
}
