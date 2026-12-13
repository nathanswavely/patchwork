/**
 * The way in for somebody who came to make a patch
 * (docs/adr/2026-12-13-someone-can-be-sent-a-link-to-make-a-patch.md).
 * There is no second signup: the account is made by the emailed link or by
 * an instance invite exactly as for anyone else. What differs is carried in
 * the destination. When it is the creation form, the signup pages ask for
 * the patch's name beside the username and go on to the form after the
 * passkey choice, not to Welcome.
 */
import { isSafeRedirectPath } from '../stores/router.svelte.js';

const FORM = '/patches/new';

// The form with its "Is this your patch to run?" question already answered:
// somebody sent here to make their patch said so by coming.
export const CREATOR_DESTINATION = `${FORM}?step=1`;

export function isCreatorDestination(path) {
  return typeof path === 'string' && path.split('?')[0] === FORM;
}

/** The form's address carrying the name typed at signup, for it to open on. */
export function creatorFormPath(name) {
  const n = (name || '').trim();
  return n ? `${CREATOR_DESTINATION}&name=${encodeURIComponent(n)}` : CREATOR_DESTINATION;
}

/** The destination an invite link carries (`?next=`), or '' for none usable. */
export function inviteNext(query) {
  const next = query?.get?.('next') || '';
  return isSafeRedirectPath(next) ? next : '';
}

/** An invite link that opens on the way to making a patch. */
export function creatorInviteUrl(url) {
  if (!url) return '';
  return `${url}${url.includes('?') ? '&' : '?'}next=${encodeURIComponent(CREATOR_DESTINATION)}`;
}
