# Feedback belongs to the quilt

Date: 2026-12-09. Status: **accepted**; implemented. Amends decisions 1
and 10 of docs/adr/2026-12-02-the-label-takes-a-message.md. Keeps
everything else that record decided about the form: who may write, the
four topics, what a bug report carries, where a message lands, and that
it is not a conversation (as amended by
docs/adr/2026-12-08-a-message-gets-one-answer.md).

## Context

The form for writing to the people who run a quilt was built into the
Label, under the stewards and above the stewards' own words. The Label is
the quilt's statement of how it is run, and opening that statement on a
form made it read like a contact page.

The Label already had a second way in: `feedback_url`, a link a steward
may set, shown as a "Send feedback" button. On the first quilt it is the
project's public issue tracker. Once the form had moved lower down the
Label, the two sat side by side as "Send feedback" and "Write to the
people who run this quilt", with nothing to say which a visitor wanted.
Someone with a problem about their account could choose the public
tracker.

The form was also tied to the Label in a way that had nothing to do with
what it does: `POST /api/v1/label/message` was a 404 until a Label was
published. A quilt whose admins had not written one had no way in at all,
though its admins were reachable all along.

## Decision

**1. The form is the quilt's feedback, at `/feedback`.** It is called
Feedback, its heading is "Send feedback", and it works whether or not a
Label is published. The API route keeps its name, since what clients call
is not what a reader sees, and no longer checks the Label.

**2. Every page links to it.** "Feedback" is in the page footer and in the
quilt and map's attribution strip, beside Privacy and Terms, and is shown
whether or not a Label is published. It carries the page it was opened
from, which the form attaches only to "something is broken". It replaces
"Report a problem", which opened the same form on a bug and so named one
of its four uses as if it were the whole door. The Label links to it as
"Send feedback", in the row with "Support this quilt".

**3. The public link is the alternative, offered under the form.**
`feedback_url` is no longer a button on the Label. The feedback page
names it by its host below the form ("Rather say it in public? This quilt
also takes feedback at …"), and the admin field is "Public feedback link".
`GET /api/v1/label` sends it whether or not the Label is published, so
the feedback page can offer it either way.

**4. Old links still land.** `/label?write=…&from=…` is passed on to
`/feedback?topic=…&from=…`. The admin queue's tab is "Feedback" and keeps
`?tab=messages`, so links already sent in notifications still open it.

## Consequences

- `POST /api/v1/label/message` accepts a message on a quilt with no
  published Label (201 where it was 404). `GET /api/v1/label` gains
  `feedback_url` on its unpublished answer. A reply to a message
  (`label.reply`) links to `/feedback` rather than `/label`. These are
  changes to what `/api/v1` returns, for a release's client section.
- The default Privacy Policy and User Agreement point to the feedback
  form rather than to "the form on the Label". An instance that has
  overridden either document keeps its own words.
- The mobile Label sheet over the quilt does not link to Feedback; a
  person on a phone reaches it from any other page's footer or from the
  Label.
