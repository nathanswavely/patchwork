# A suspended account signs in to one page

Date: 2026-12-12. Status: **accepted**; implemented. Changes what
suspension means. Applies docs/adr/012 (the personal export), docs/adr/086
(deleting your own account), docs/adr/2026-12-02-the-label-takes-a-message.md
and docs/adr/2026-12-08-a-message-gets-one-answer.md (the feedback queue and
its one reply). Settles the second question parked from the Neon security
review (PR #614), which proposed refusing a suspended account sign-in
altogether.

## Context

Suspension was a write block. `AuthRequired` refused a suspended session
any method but GET, `AdminRequired` refused it everything, and suspending
revoked every live session. Sign-in itself never checked, so a suspended
person signed straight back in and kept every read their roles gave them:
members-only events, closed proposal records, a patch's noticeboard, its
member list with contact items. A person suspended for what they did in a
room could still sit in it and read.

What they could not do was the two things a suspended person has the most
reason to want. Nothing said why the app had stopped working; the one word
was in a notification. And the feedback form, the only way to reach the
people who run the quilt, is a POST, so it was refused.

Refusing sign-in altogether (#614) closes the rooms, and also closes the
download of a person's own data, deleting their own account, and any way
to ask for the decision to be looked at again.

## Decision

**A suspended account signs in, and lands on one page.** The page says the
account is suspended and since when, and offers four things:

- **Download my data**, the personal export (docs/adr/012), unchanged.
- **Ask them to look again**: an appeal, which is a message in the
  feedback queue marked `appeal` (topic `account`), so the stewards answer
  it where they answer everything else. One is open at a time; once it is
  answered the person may write again. The stewards' one reply
  (docs/adr/2026-12-08-a-message-gets-one-answer.md) is shown on the page,
  because a suspended session cannot read its notifications.
- **Delete the account** (docs/adr/086), with the step-up it always takes.
  Adding a passkey is reachable so that step-up can be given; it opens
  nothing else.
- **Sign out.**

**Everything else refuses the session.** `middleware.SuspendedMayReach`
is the list of routes, matched on the route pattern the mux chose, so a
path parameter cannot widen it. Off the list, an `AuthRequired` route
answers 403 with `"suspended": true`, reads included, and an
`AuthOptional` read treats the session as signed out. Public pages stay
readable, exactly as they are to anybody signed out; nothing members-only
is. `AdminRequired` keeps its own check, so an admin route cannot be
opened by adding it to the list.

`TestASuspendedSessionGetsNothingAVisitorWouldNot` walks the whole route
table with a suspended session and holds every route off the list to
"refused as suspended, or answered exactly as a visitor is answered".

The web app shows the page in place of every surface for a suspended
session, except the privacy policy and terms, which the page links to.

## Consequences

- A suspended member loses the reads they kept until now. That is the
  point, and the old test that asserted the read was changed.
- The appeal is not a new queue, table or notification type. It is one
  column on `label_messages`, so it travels, is kept and is exported
  exactly as a message is.
- The page does not say why. Suspension stores no reason today; a
  reason field on the suspend action is a separate change.
- Lifting a suspension needs no new act: the next request reaches
  everything again.
