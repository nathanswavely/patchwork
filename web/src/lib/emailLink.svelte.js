/**
 * Asking for a sign-in link by email, and finishing by the code its page
 * shows on another device (docs/adr/2026-09-28-a-link-knows-where-it-was-
 * asked-for.md). One copy of the round trip, held by every page that has an
 * email field: the sign-in page, and the page somebody is sent to make a
 * patch (docs/adr/2026-12-13-someone-can-be-sent-a-link-to-make-a-patch.md).
 * `EmailLinkSent` draws what follows the request.
 *
 * `getRedirect` answers where the person was headed, '/' for nowhere in
 * particular. It is asked at the moment of each act, so a page may derive it.
 */
import { api } from './api.js';
import { login } from '../stores/auth.svelte.js';
import { navigate, isSafeRedirectPath } from '../stores/router.svelte.js';

export function createEmailLink(getRedirect = () => '/') {
  let email = $state('');
  let sent = $state(false);
  let error = $state('');
  let loading = $state(false);

  // The code the link's page shows when it opens somewhere other than this
  // browser. Typing it here finishes the sign-in in the tab that asked.
  let code = $state('');
  let codeError = $state('');
  let codeLoading = $state(false);
  // The code proved an address with no account on a closed quilt.
  let inviteRequired = $state(false);

  async function request() {
    error = '';
    loading = true;
    const rawRedirect = getRedirect();
    const redirectTo = isSafeRedirectPath(rawRedirect) ? rawRedirect : '/';
    // Persist redirect so it survives the magic link round-trip.
    if (redirectTo !== '/') {
      try {
        localStorage.setItem('patchwork_auth_redirect', redirectTo);
      } catch { /* storage may be unavailable */ }
    }
    try {
      await api('auth/magic-link', {
        method: 'POST',
        body: { email },
      });
      sent = true;
    } catch (e) {
      error = e.message || 'Failed to send link';
    } finally {
      loading = false;
    }
  }

  async function verifyCode() {
    codeError = '';
    codeLoading = true;
    const rawRedirect = getRedirect();
    const redirectTo = isSafeRedirectPath(rawRedirect) ? rawRedirect : '/';
    try {
      const res = await api('auth/magic-link/verify', {
        method: 'POST',
        body: { email, code },
      });
      if (res?.status === 'invite_required') {
        inviteRequired = true;
        return;
      }
      if (res?.status === 'username_required') {
        // A first sign-in: the username is chosen, never derived
        // (docs/adr/013), so the same completion page the link leads to.
        navigate(
          '/signup/complete?token=' + encodeURIComponent(res.signup_token) +
            (redirectTo !== '/' ? '&redirect=' + encodeURIComponent(redirectTo) : '')
        );
        return;
      }
      await login();
      navigate(redirectTo);
    } catch (e) {
      codeError = e.message || 'That code did not work';
    } finally {
      codeLoading = false;
    }
  }

  // "Use a different email": back to the field, and the code goes with it.
  function reset() {
    inviteRequired = false;
    sent = false;
    email = '';
    code = '';
    codeError = '';
  }

  return {
    get email() { return email; },
    set email(v) { email = v; },
    get code() { return code; },
    set code(v) { code = v; },
    get sent() { return sent; },
    get error() { return error; },
    get loading() { return loading; },
    get codeError() { return codeError; },
    get codeLoading() { return codeLoading; },
    get inviteRequired() { return inviteRequired; },
    // True once the request has left the field behind, so a page can step
    // its own heading aside for EmailLinkSent.
    get past() { return sent || inviteRequired; },
    request,
    verifyCode,
    reset,
  };
}
