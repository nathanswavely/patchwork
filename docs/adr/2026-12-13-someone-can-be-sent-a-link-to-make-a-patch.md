# Someone can be sent a link to make a patch

Date: 2026-12-13. Status: **accepted**; implemented. Builds on
docs/adr/040 (onboarding is statements), docs/adr/075 (Welcome is one
screen), docs/adr/2026-12-05-anyone-can-tell-the-owner.md (a link anyone
sends, carrying nothing) and
docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md.
Held to docs/adr/068 (no third explaining surface).

## Context

A quilt grows by people making patches, and nothing on the way in offered
it. Welcome had one button, into discovery. Discovery offers "Add a patch"
only on a quilt with none. On any other quilt the form was in the user
menu and on the dashboard, which a new account has not opened yet.

A person recruited to make a patch fared no better. Sent the form's own
address, they met a sign-in screen that said "Join" and nothing about why
they were there, and after signing up, a Welcome button that said
"Continue".

## Decision

**1. Welcome has a door to the form.** Under "Build your quilt" sits
"Here to create a patch?", which dismisses onboarding and opens the
creation form. A door and never a step: docs/adr/075 took the steps out of
Welcome and this puts none back. It is shown only to somebody who arrived
with nowhere particular to go. Somebody carried here on the way to another
page keeps the two buttons they had.

**2. A page at `/start` is the link to send.** Public and standalone, like
the page for an unclaimed patch's owner. It is written to a person who
runs a group: one sentence on what a patch is, the quilt they would be
joining with its patch count, and an email field whose button reads
"Create your patch". A signed-in reader gets the button alone, and the
link to copy.

**3. The link carries nothing, so it grants nothing.** No token, no
inviter, no count of who opened it. The account is made by the emailed
link, exactly as on the sign-in page. Where the quilt takes new accounts
by invitation, or cannot send mail (`email_enabled` on the public instance
read), the page makes none: it says accounts are by invitation and offers
sign-in and the way to ask for one.

**4. The page is a doorway and does not explain.** docs/adr/068 admits two
explaining surfaces and wrote its test to fail a page called "Getting
started". So this one lists no features and makes no claim about what a
patch does beyond Welcome's own sentence. It links to About and to the
lining for the rest.

**5. There is no second signup.** An account is still made by the emailed
link or by an instance invite, through the same two requests, and no
route changed. What marks a creator is the destination they carry: the
creation form. Both account pages then ask one more thing, the patch's
name, beside the username, and go on to the form in place of Welcome. The
form opens on its first step with the name filled in and without "Is this
your patch to run?", which coming here already answered. The patch is
still made by the form's one request
(docs/adr/2026-12-04-a-patch-is-made-in-four-steps.md).

**6. The passkey choice comes before the form, on every door.** The
ordinary pattern: the account is anchored on a verified address or an
invitation, and a passkey is offered the moment it exists, with a way to
decline. A carried destination used to leave the completion page as soon
as the session existed, so the "You're in" screen and its passkey offer
were never shown; for a creator the page now holds the destination until
that screen is answered. On the invite page the floor of docs/adr/071 is
untouched: where the quilt cannot send mail, a creator leaves with a
passkey or saved recovery codes like anyone else.

**7. An invite can lead to the form.** An instance invite link may carry
`?next=`, a same-origin path, and the invite dialog offers "They're
coming to start a patch", which adds the form as that destination. It is
the same link on the server; only where the page leads afterwards
differs. This is the creator's door on a quilt that takes accounts by
invitation or has no mail.

**8. The pieces are shared, not copied.** The email round trip is
`lib/emailLink.svelte.js` with the `EmailLinkSent` component, used by the
sign-in page and by `/start`. The creator's destination and its helpers
are `lib/creatorFlow.js`, and the name field is `CreatorPatchName`, used
by both account pages.

**9. The two names are kept apart on the screen that asks for both.** A
person once typed their group's name as their own username and then made
the patch, and a username cannot be changed. So for a creator the page is
headed "Your patch, and you" and is in two parts: "Your patch" first, with
its name, and then "You", with a sentence saying the account is the
person's own and separate from the patch. A username or display name that
matches the patch's name (letters and digits compared, so punctuation and
spacing do not hide it) gets a note under that field. The note refuses
nothing: a solo act may share a name with its patch.

The person this happened to came through the ordinary signup, where there
is no patch name to compare against. So both account pages say it to
everybody else in one sentence above the username (`PersonNotPatchNote`):
the account is the person, not their patch. The
username's example on the emailed-link page was "gallery-row-gal", which
reads like a place, and is now a person's name.

**10. A patch is called a patch.** CONTEXT.md lists "group" among the
words to avoid for one, and the first drafts of this copy used it
throughout. The page at `/start` says once what a patch is, with the kinds
of thing the About page names, and every other string here says "patch"
and tells it apart from the person. Nothing else is explained.

## Not done


- **A place in the app that offers the link.** The page offers it to a
  signed-in reader; nothing else points at it yet.
- **A visitor-count pattern.** `/start` is counted under "(other)" until
  `usageKnownRoots` learns it.
- **The same passkey gap on other carried destinations.** Somebody who
  signs up on the way to a claim still leaves the completion page before
  the passkey offer. Only the creator's path was changed here.
- **Welcome for a creator.** They go from the passkey choice to the form
  and meet Welcome only if they leave the form without making a patch.
