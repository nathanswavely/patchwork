# A quilt can take new accounts by invitation only

Date: 2026-12-04. Status: **accepted**; implemented. Closes #512. Relates to
docs/adr/013 (usernames are chosen), docs/adr/014 (quilt settings),
docs/adr/070 (the first account is claimed with a token), docs/adr/071
(every account leaves signup with a way back in) and
docs/adr/2026-09-28-a-link-knows-where-it-was-asked-for.md.

## Context

Until now there was no way to close registration. Anyone who could receive
mail at an address could finish signup, so a quilt was closed only when it
had no mail relay, which `internal/auth/bootstrap.go` already calls an
accident and not a lock. Hosted quilts are about to come up with a relay,
and a steward who wants a closed community had no way to have one.

The pieces existed: an instance admin makes an invite link
(`POST /api/v1/auth/invite-link`) and a person redeems it
(`POST /api/v1/auth/invite`). What was missing is a switch that makes the
invite the only way to a new account.

## Decision

**1. The switch is a quilt setting, not a config key.** `invite_only` in
`instance_settings`, off by default, changed by an instance admin at
Admin → Settings → Accounts (`PATCH /api/v1/admin/settings`) and audited as
`admin.invite_only_set`. Who may join is the community's decision, made by
its stewards. A host running the unmodified binary never has to render a
community's membership policy into its config, and nobody has to redeploy to
change it (docs/adr/014's line between identity and deployment).

**2. It refuses at the point an address is proven, not at the request.**
`POST /api/v1/auth/magic-link` is unchanged: same answer, same email, same
row, for every address. When the link is opened in the browser that asked
(`POST /api/v1/auth/magic-link/open`) or its code is typed
(`POST /api/v1/auth/magic-link/verify`), an address with an account signs in
as before. An address with no account gets `{"status":"invite_required"}`
where it used to get `username_required` and a signup token, and the row is
spent.

That answer reaches only somebody who has just proven they hold the
mailbox, which is exactly who `username_required` already told the same
thing. So the request endpoint stays unable to say whether an address has an
account, which is why every request gets the same answer.

Refusing at the request was considered and rejected. Sending nothing leaves
the uninvited person waiting for mail that will never come. Sending a
different email ("this quilt is invite only") is also private to the
mailbox, but it adds a second message and a lookup on the request path, and
it moves the check away from the one place an account is actually minted.

**3. A signup token already issued stops working.** `POST /api/v1/auth/signup`
refuses while the switch is on. A token minted in the hour before an admin
closed the quilt would otherwise still open it.

**4. Invites are untouched.** Redeeming an invite link creates an account
whether the switch is on or off. Existing accounts sign in by passkey, link,
code and recovery code exactly as before. Only an instance admin makes an
invite link, so on a closed quilt the stewards decide who gets an account,
and a patch admin who wants somebody in asks them.

**5. The first account is never closed out.** While a quilt has no accounts
the switch does not apply, and the bootstrap token (docs/adr/070) is the
lock, as it already is. A quilt provisioned with `invite_only` set can still
be claimed by its operator. The moment one account exists, the switch
applies.

**6. It is said in public, before anybody types an address.**
`GET /api/v1/instance` carries `invite_only`. The sign-in page opens on
sign-in rather than on "Join", drops "Create an account", and says new
accounts on the quilt are by invitation. The global bar offers Log In in
place of Sign Up, and the About page says what the sign-in page says. The
link's page and the code form
say the same thing when they meet an address with no account.

**7. The words keep it apart from patch doors.** A patch's
`membership_policy` of `invite_only` is about joining a patch, and the UI
says "join" and "member" for it. This setting is about accounts on the
quilt, and every string for it says "account" and never "join" or "member":
"New accounts on this quilt are by invitation." Somebody with an account on
a closed quilt can still follow or join an open patch on it.

## Consequences

- A client built against an earlier release can now meet an unknown
  `status` value (`invite_required`) from `magic-link/open` and
  `magic-link/verify`, but only on a quilt whose admin has turned the switch
  on. The release notes list it as client-breaking for that reason.
- The switch means the same thing with or without a mail relay. Without
  one, sign-in links print to the server log, so the switch is what stops
  an operator who reads a stranger's link out of that log from creating an
  account by accident.
- Not covered: turning email sign-in off entirely, so that a guessed code
  cannot reach an existing account. That is a separate setting (#512's last
  section) and touches the same code.
