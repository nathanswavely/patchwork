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
joining with its patch count, and one button to the ordinary form, through
signup when signed out. A signed-in reader is also offered the link to
copy.

**3. The link carries nothing, so it grants nothing.** No token, no
inviter, no count of who opened it. On a quilt that takes new accounts by
invitation the page says so and offers sign-in and the way to ask for an
account, exactly as the owner page does. Making accounts on such a quilt
stays with its instance invites.

**4. The page is a doorway and does not explain.** docs/adr/068 admits two
explaining surfaces and wrote its test to fail a page called "Getting
started". So this one lists no features and makes no claim about what a
patch does beyond Welcome's own sentence. It links to About and to the
lining for the rest.

**5. The way in says where it leads.** Sign-in reached from the page reads
"Create your account" with the reason (`context=create`, beside the owner
context), and Welcome's button reads "Create your patch" when the form is
where the person was headed.

## Not done

- **An instance invite that carries the form as its destination**, which
  is what an invitation-only quilt would need. It touches the invite
  routes and is its own change.
- **A place in the app that offers the link.** The page offers it to a
  signed-in reader; nothing else points at it yet.
- **A visitor-count pattern.** `/start` is counted under "(other)" until
  `usageKnownRoots` learns it.
