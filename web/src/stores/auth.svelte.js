import { api } from '../lib/api.js';
import { loadMemberships, clearMemberships } from './memberships.svelte.js';

let user = $state(null);
// Whether the initial checkAuth() round-trip has resolved (success or
// failure). Routes that behave differently for logged-in vs logged-out
// visitors (e.g. /login) should wait on this before deciding what to
// render, so a session cookie that hasn't been validated yet doesn't
// cause a flash of the wrong content.
let authChecked = $state(false);

/**
 * Get the current user (reactive).
 */
export function getUser() {
  return user;
}

/**
 * Whether the user is logged in. A suspended account is not: its session
 * reaches one page and nothing else
 * (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md), so
 * every surface that asks this treats it as signed out.
 */
export function isLoggedIn() {
  return user !== null && !user.suspended_at;
}

/**
 * Whether the signed-in account is suspended. The app shows the suspension
 * page in place of everything else (Root.svelte).
 */
export function isSuspended() {
  return !!user?.suspended_at;
}

/**
 * Whether the initial auth check has completed.
 */
export function isAuthChecked() {
  return authChecked;
}

/**
 * Whether the user is an admin.
 */
export function isAdmin() {
  return user?.role === 'admin';
}

/**
 * Whether the user holds the trusted-contributor grant (docs/adr/026):
 * an instance-level grant that reaches unclaimed patches only. Not a rung
 * between member and admin — never use it to widen anything on a claimed
 * patch.
 */
export function isTrustedContributor() {
  return user?.trusted_contributor === true;
}

/**
 * The per-patch scope of the same grant (docs/adr/2026-09-18-trust-has-a-
 * scope-and-a-suggestion-carries-its-calendar): the unclaimed patches this
 * person may speak for without holding the quilt-wide flag, as `auth/me`
 * lists them — `{ id, slug, name }`, already filtered to patches still
 * unclaimed. Memberships cannot carry this (an unclaimed patch admits
 * nobody), so it is the one place a client can enumerate that reach. Like
 * the flag, it widens nothing on a claimed patch; the server has already
 * dropped those, and a caller still checks status before acting.
 */
export function getTrustedPatches() {
  return user?.trusted_patches || [];
}

/**
 * The active patches whose own admins let this person post events without
 * review (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md)
 * — `{ id, slug, name }`. Kept apart from getTrustedPatches() on purpose:
 * that list is the unclaimed patches a person may speak for (feeds, the link
 * handshake), and this grant opens posting their own public events and
 * nothing else. A caller that read the two as one would offer the wider
 * reach on the narrower grant.
 */
export function getPatchTrustedOn() {
  return user?.patch_trusted_on || [];
}

/**
 * Called after auth succeeds. Fetches user profile.
 */
export async function login() {
  try {
    user = await api('auth/me');
    if (!user?.suspended_at) loadMemberships();
  } catch {
    user = null;
  } finally {
    authChecked = true;
  }
}

/**
 * Log out the current user.
 */
export async function logout() {
  try {
    await api('auth/logout', { method: 'POST' });
  } catch {
    // Ignore errors
  }
  user = null;
  clearMemberships();
}

/**
 * Check auth on app init. Sets user if session is valid.
 */
export async function checkAuth() {
  try {
    user = await api('auth/me');
    if (!user?.suspended_at) loadMemberships();
  } catch {
    user = null;
  } finally {
    authChecked = true;
  }
}
