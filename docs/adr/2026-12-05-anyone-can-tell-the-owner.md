# Anyone can tell the owner

Date: 2026-12-05. Status: **accepted**; implemented. Builds on
docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md (intros),
docs/adr/030 (claims are assertions, anchored on a vetted domain),
docs/adr/042 (state is worn, not disguised as an action) and
docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md.

## Context

The intro record found that the owner of an unclaimed patch never learns
the page exists, and answered it with a message only an instance admin
sends. That covers the people the admin can find an address for. The
people who actually know who runs a venue or a band are its regulars:
the visitor reading the page, who has the drummer's number in their phone.
Today that visitor's only move is to send the patch's own URL, which opens
on a page written to visitors. The first line its owner reads is "No one
runs this patch yet."

## Decision

**1. Every unclaimed patch offers its visitors a link to send.** The
unclaimed line in the patch header gains "Know whose it is? Send them a
link", which opens a sheet with a ready-made message and the link, to
copy or share. Shown to anyone, signed in or not, except a viewer whose
own claim on the patch is in progress. It applies to every unclaimed
patch, not only community submissions: to the person a page is about, an
admin-made listing and a submitted one are the same thing.

**2. The link proves nothing, so it skips nothing.** Anyone can copy it
and send it to anyone, themselves included. The intro's claim shortcut
counts as the email leg of a claim only because an admin chose a mailbox
at the patch's vetted domain (2026-10-16, decision 6). A visitor's link
has no such anchor. It carries no token and leads to the same claim page
"If it's yours, claim it" does, where the claimant proves ownership the
ordinary way.

**3. Patchwork sends nothing.** The visitor sends the message themselves,
by text, DM or email, the way an intro on a social link is copied out by
hand. So the quilt's domain never writes to a stranger because a visitor
asked it to, which keeps 2026-10-16 decision 2 whole: only an instance
admin spends the quilt's sending reputation.

**4. One fixed link per patch, recording nothing.** The link is
`/patches/{slug}/yours`. No per-inviter token, no table, no count. A
per-inviter link could say "Sam thinks you run this" and tell Sam when the
page is claimed, but it stores who pointed whom at which venue and shows a
visitor's name to a stranger. That can be added later as an opt-in; it is
not needed for the link to work. The page can therefore say truthfully
that nobody is told whether the link was opened.

**5. The link opens a page written to the owner.** `/patches/{slug}/yours`
is public and standalone, in the threshold shell beside sign-in and invite
redemption, because the person it is for almost never has an account. It
says, in order: someone in the community put this on the quilt and thinks
you run it; what is on the page; what claiming does and what it asks you
to prove; that ignoring it is fine; and how to be taken down (claim it and
take it down, or write to the stewards through the Label when one is
published). Signed out, Claim leads to sign-up in Login's owner context
and back to the claim. A claimed patch, or a missing one, says so instead.

**6. A closed quilt does not offer sign-up it cannot honour.** On an
invite-only quilt a person with no account cannot finish sign-up from
this page. The page says new accounts are by invitation and points to the
Label's message form (topic "My account") where one is published, or to
whoever sent the link where it is not, beside "I have an account".

**7. One switch with intros.** The affordance follows
`outreach_enabled`, the switch that already governs intros (2026-10-16,
decision 9), now also carried on the public `GET /api/v1/instance` as
`outreach_enabled` because the visitor who sees the line is usually signed
out. A quilt that writes to nobody who did not ask first does not ask its
visitors to write on its behalf either. The SPA treats the switch as off
until the payload says otherwise, so a quilt that turned it off never
shows the line while loading. The page itself still renders with the
switch off: a link sent earlier keeps working, and the page reaches out to
nobody.

## Rejected alternatives

- **The link counts as proof, or as part of it.** It turns "know whose it
  is?" into "claim anything by sending yourself the link."
- **Patchwork emails or texts the address the visitor types.** Spends the
  quilt's domain on a stranger's word, and turns any visitor into a sender
  of unsolicited mail from the quilt.
- **A per-inviter link, now.** See decision 4.
- **Sending the patch's own URL.** That page is written to visitors and
  opens on "No one runs this patch yet."
- **A second setting for this.** Two switches for one policy, "does this
  quilt reach out to people who did not ask", would drift.

## Consequences

- `GET /api/v1/instance` carries `outreach_enabled`. No other API change.
- A new SPA route, `/patches/:slug/yours` (`PatchForOwner`), standalone,
  public, and exempt from the onboarding redirect. It falls under
  `/patches/?*/*` in the Apple applinks claim, so it stays the browser's.
- An admin who sends an intro cannot see that a visitor already sent the
  link. The intro's "one message" rule is about the quilt's own voice, so
  this is accepted; a per-inviter link is where it would be fixed.
- The intro switch at Admin → Settings → Outreach says it also governs
  this.
