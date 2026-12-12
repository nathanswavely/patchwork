# The Label takes a message

Date: 2026-12-02. Status: **accepted**; implemented (migration
`20261203T052005_label_messages.sql`). Relates to docs/adr/023 (the
Label), docs/adr/028 (legal defaults), docs/adr/018 (email is optional) and
docs/adr/077 (no dependency that needs a key).

## Context

The default Privacy Policy and User Agreement both send a reader to the
Label: "contact the stewards listed on the Label", "they are the people to
ask" (`internal/handler/legal_defaults.go`). The Label then names a steward
by handle and offers two links the quilt may set, `feedback_url` and
`support_url`. Neither is a way to reach a person. On the first quilt the
feedback link is a public issue tracker and the support link takes
donations, so the only route for "someone here is harassing me and I
cannot sign in" was a public bug report. The documents promised a door
the Label did not have.

Apple's Guideline 1.2 asks for "published contact information so users can
easily reach you", which is how this was noticed. The promise was already
Patchwork's own.

An address in a steward's blurb would close the gap on one quilt and leave
it open on every fork, and it publishes a personal inbox to scrapers. The
people who most need this door are also the ones a report button cannot
serve: someone locked out, someone suspended who disputes it, someone with
no account who is named in a public event.

## Decision

**1. The Label carries a form: write to the people who run this quilt.**
It is on every quilt whose Label is published, with nothing to configure.
*Amended 2026-12-09
(docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md): the form is the
quilt's feedback, at `/feedback`, linked from every page's footer and from
the Label, and it no longer waits for a Label to be published.*

**2. Anyone can use it, signed in or not.** A signed-in message carries the
sender's account. A signed-out one may give an address to answer.

**3. It lands where reports land, and rings the same bell.** The message
joins the instance queue beside reports about patches, events and people,
and notifies the instance admins (see "A report nobody answers goes up a
step", decision 5). Where the quilt has a mail relay it is also mailed to
them; where it has none, the queue is enough (docs/adr/018).

**4. It goes to the instance admins, and the form says "the people who run
this quilt".** A steward is a stated responsibility, not a permission
(CONTEXT.md, **Steward**), so a listed steward without the admin role does
not hold the queue. The form does not claim otherwise.

**5. There is no answer inside Patchwork.** This is a door for a message to
the quilt, and it does not become a mailbox between people. The admin
answers at the address given, or acts and marks it handled. A signed-in
sender who gave no address is answered through the notification a resolved
report already sends its reporter. *Amended 2026-12-08
(docs/adr/2026-12-08-a-message-gets-one-answer.md): marking a signed-in
sender's message handled may carry one reply, which reaches them in place
of that notification and can reach their mailbox. Still no thread.*

**6. It defends itself with what the binary already has.** The unauthed
rate limit, a length cap and a field a person never sees. No third-party
challenge: a fork cannot be made to hold a key (docs/adr/077).

**7. Messages stay behind in a seamrip and are the admins' to clear.** They
are about this instance's running, like reports (docs/adr/081, decision 7).
The privacy policy says what is kept: the message, the account or the
address given, and when.

**8. The form asks what the message is about, and a bug is one of the
answers.** Four choices: *a person or something posted*, *my account*,
*something is broken*, *something else*. The queue shows the choice and can
be narrowed by it. A person with a bug should not need an account on an
issue tracker to say so.

**9. A bug report says what it was sent from, and shows the sender first.**
*Something is broken* attaches the page or screen it was opened from, the
quilt's version, and the client: the browser, or the app's version, build
and system. The form lists these above the Send button. Nothing else is
collected, and the other three choices attach nothing.

**10. A bug goes to this quilt's admins, not to the project.** A fork's
bugs may be the fork's. The admin who reads one decides whether it belongs
upstream, and `feedback_url` stays on the Label as the quilt's public
tracker, if it has one. *Amended 2026-12-09
(docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md): it is offered on
the feedback page, under the form, rather than as a button on the Label.* `support_url` is still where a quilt takes money.

## Consequences

- `POST /api/v1/label/message`, open and rate-limited, taking a topic, the
  text, an optional address, and for a bug the three facts in decision 9.
  One new row type in the instance queue, with `dismiss` and `handled`.
- The web's Label page grows the form under the stewards, and a "Report a
  problem" link in the footer opens it on *something is broken*. The iOS
  app's Label screen follows, with the same entry on the account menu.
- The default legal text is true as written. A quilt with customized
  documents changes nothing to get the form.
- An app store's "support URL" can be the quilt's `/label`.

## Considered options

**An email address in the steward's blurb.** No code, and the first
thought. Rejected as the answer: it fixes one quilt, exposes a personal
inbox, and depends on each steward remembering.

**Signed-in only.** Stops most spam. Rejected because the people locked
out are the people this is for.

**A separate bug-report form.** Rejected. It is the same door, the same
queue and the same people, and a reader should not have to work out which
of two forms their problem belongs in.

**Sending bugs straight to the project's tracker.** Rejected: a fork is
not the project, an issue is public, and a quilt cannot be made to hold a
tracker's key (docs/adr/077).

**A message thread with the stewards.** Rejected. It is direct messages by
another name, and Patchwork has none on purpose.
