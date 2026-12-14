# A fresh sign-in can change your passkeys

Date: 2026-12-14. Status: **accepted**; implemented. Supersedes the
enrollment sentence of docs/adr/017 ("enrollment needs only the session
they already hold") and narrows docs/adr/099's note that a recovery code is
the way through for someone without a passkey. Settles issue #624, the
first question parked from the Neon security review (PR #614).

## Context

Anyone holding a session could add a passkey, remove one, or make a new
set of recovery codes. A stolen session cookie could therefore add its own
passkey or replace the codes, turning a session that ends, or that its
owner can revoke, into lasting access, and could delete the owner's real
passkey on the way out.

#614 answered with step-up for these actions once the account holds any
factor. Step-up asks for exactly what a person who lost their passkey no
longer has, so somebody with no recovery codes could never add a new one
or delete the dead one, even after signing in again by email link.

## Decision

The four routes that change how a person proves who they are,
`POST /api/v1/auth/webauthn/register/{begin,finish}`,
`DELETE /api/v1/auth/credentials/{id}` and `POST /api/v1/auth/recovery-codes`,
pass when any one of these holds:

- **The account has no factor yet**: no passkey and no unused recovery
  code. There is nothing yet for a stolen session to take over, and on a
  quilt with no mail relay the session may be the only door.
- **Step-up is live** on the session (docs/adr/017, docs/adr/099).
- **The session is fresh**: created in the last 15 minutes
  (`auth.FreshSessionWindow`), by any sign-in, email link included. A
  stolen old cookie fails; a locked-out person signs in again.

Otherwise the answer is 403 with `sudo_required` or `passkey_required`
and `fresh_signin_minutes`, and the step-up dialog says that signing out
and back in is a second way through.

A fresh sign-in opens nothing else. Wipe, export, promotion and every
other step-up route still need a passkey or a recovery code older than the
sign-in, and a recovery code minted by a fresh session still cannot open a
step-up window (docs/adr/099). The rule depends on `sessions.created_at`
meaning when somebody signed in: anything that ever refreshes or exchanges
a session must carry the original `created_at` forward.

Fifteen minutes rather than ten, because an email link can be slow to
arrive and people often add a passkey a few minutes after signing in.

## Consequences

- On a quilt with no mail relay, someone who lost every factor but still
  holds an old live session could repair it before this and cannot now. To
  the server they look exactly like a thief holding a stolen cookie. Their
  way back is an instance admin setting an address (docs/adr/072) or, later,
  an admin-issued sign-in link, which would need its own record.
- A patch admin stays a human channel for account recovery, never a grant
  (issue #624): anybody can make a patch, so a recovery power there would
  be an account-takeover path.
