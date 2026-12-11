# A patch can be joined by a link

Date: 2026-12-10. Status: **accepted**; implemented. Takes up what
docs/adr/001 deferred ("patch-scoped invites … deserve their own design").
Applies docs/adr/098 and
docs/adr/2026-12-02-an-invitation-sits-beside-a-follow.md (an invitation
asks, the person answers), docs/adr/090 (a patch that has moved starts
nothing), docs/adr/2026-12-07-joining-says-where-you-are-listed.md,
docs/adr/2026-09-28-a-link-knows-where-it-was-asked-for.md (a GET spends
nothing) and docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md.

## Context

A patch's admins had one way to ask somebody in: by username
(docs/adr/098). That needs the person to have an account already and the
admin to know its handle. The grassroots case is the opposite one. A band
adds its drummer, a co-op adds the people at tonight's meeting, and what the
admin has is a group chat, a flyer or an email address.

The form for it also lived in Settings → Roles and requests, one link away
from the roster, and the roster's empty state already told admins to "share
your patch's invite link", which no patch had.

## Decision

**1. Two more ways to ask, beside the username.** A patch has at most one
**invite link**, used by many people. An admin can also have the quilt
**email an invitation** to an address; each address gets a link of its own
that works once. Both live in `patch_invites`.

**2. A link asks and never admits.** Opening one shows a page naming the
patch and who invited. The membership is made when a signed-in person
presses Join there (`POST /api/v1/patch-invites/{token}/accept`), choosing
whether to be listed as the join sheet has them choose. The handler writes
an open invitation onto the person's row, as `InviteMember` would have, and
then calls `acceptInvitedRow`, so there is still one write that makes a
member out of an invitation. Reading the page
(`GET /api/v1/patch-invites/{token}`) spends nothing, so a mail scanner that
fetches the link changes nothing.

**3. It skips approval, and nothing else.** On an approval-required or
invite-only patch a link joins directly: an admin handed it out, which is
the admin's answer given in advance. A request already waiting is answered
by it. A ban is not: a banned person is refused (403), because a link must
never be a quieter way back in than reinstating somebody. A patch that has
moved makes no links and takes no joins by one.

**4. It never makes an account.** Signing in or signing up is the quilt's
own door, reached from the link's page with a return path. On a quilt that
takes new accounts by invitation only, a patch's link therefore admits
people who already have an account and nobody else, and its page says so.
Letting a patch link mint accounts would hand every patch admin the decision
that record gives the stewards.

**5. It never carries a role.** Everybody arrives a member. Making an admin
stays a separate and deliberate act, by whatever mechanism the patch's
leadership model names (docs/adr/051). An "invite as admin" was considered
for the band and declined by the owner: one more step is the right cost for
handing somebody the patch.

**6. A link has an end.** 1, 7 (the default) or 30 days; there is no
"never". An admin can turn it off, or make a new one, which stops the old
one at once. There is no cap on uses: the expiry and the off switch are the
controls, and the link's row states how many people have joined by it.
Discord's experience is the precedent both ways: its list of live links
with a count is worth copying, and its never-expiring link is what most
raids arrive through.

**7. The link's token is kept readable; an emailed one is not.** An admin
has to be able to copy the same link again next week and print it as a QR
code, so the link row keeps its token beside the hash. What it opens is
membership of one patch, never an account or a session. An emailed
invitation keeps only the hash, since the only copy that matters is the one
in the mailbox.

**8. The email is fixed, rationed, and never an oracle.** The message is
`patchInviteMail` and nothing in it is typed by the admin, because it is
mail to somebody who has not asked for any, sent under the quilt's name.
Until now only instance admins could cause mail to a stranger (the intro,
docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md). A patch admin
now can, within: ten addresses a request, fifty open invitations a patch,
and a per-account ration of twenty with one back every ten minutes. The
route never looks an address up, so its answer is the same whether or not
the address has an account. Sending to an address already invited replaces
its link, which is also how an invitation is sent again. Without a mail
relay the route answers 409 and the dialog does not offer it.

**9. An address is held only while its invitation is open.** The row is
deleted when the invitation is used, taken back, or expired (swept on every
admin read and write for that patch). Addresses never reach the audit log,
which instance admins read. The shipped privacy policy says this.

**10. The patch's admins alone.** Every admin route is behind
`invitationRoom`: an active admin of the patch, and a 404 for everybody
else, an instance admin holding no role there included (docs/adr/115).
Members inviting is not built.

**11. The Invite button is on the roster.** Patch admins see Invite at the
top right of the Members page. It opens one dialog with three tabs: someone
here (the username form and the followers, moved from Settings), by email,
and share a link. The Invited list on both pages shows usernames, addresses
and the link.

## API

- `GET /api/v1/nodes/{slug}/invites` → `{link, emails, email_enabled}`.
  `link` is null or `{token, path, expires_at, created_at, use_count,
  created_by}`; `emails` is `[{id, email, sent_at, expires_at, invited_by}]`.
  Unpaged: one link, at most fifty emails.
- `PUT /api/v1/nodes/{slug}/invite-link` `{days}` makes or replaces the
  link. `DELETE` turns it off. Both answer the list.
- `POST /api/v1/nodes/{slug}/invite-emails` `{emails: [...]}` → 201 and the
  list. `DELETE /api/v1/nodes/{slug}/invite-emails/{id}` takes one back.
- `GET /api/v1/patch-invites/{token}` (public) → `{kind, expires_at,
  invited_by, node: {slug, name, member_count, public_member_list,
  moved_to}, viewer_standing}`, or one 404 for unknown, expired, turned off
  and used alike.
- `POST /api/v1/patch-invites/{token}/accept` `{visible}` (signed in) →
  `{status: "active", membership_id, slug}`, with `already_member: true`
  and nothing spent for somebody already in.

Audited as `patch_invite.link_set`, `patch_invite.link_end`,
`patch_invite.email_send` (a count), `patch_invite.email_rescind` and
`membership.join_by_invite` beside the `membership.accept_invite` every
accepted invitation writes.

## Consequences

- `patch_invites` stays behind in a seamrip (links point at the old domain)
  and is kept on account deletion (the link is the patch's, `created_by` is
  provenance).
- A page that names a private patch is shown to whoever holds its link.
  Holding the link is having been told.
- An emailed link is not bound to the address it was sent to: whoever opens
  it first, signed in to any account, joins. That is right for "this is my
  other address" and acceptable because it carries no role.
- Not built: several links per patch, a cap on uses, members inviting, and
  an instance setting that lets a patch link create accounts on a closed
  quilt.
