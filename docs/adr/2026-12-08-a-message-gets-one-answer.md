# A message gets one answer

Date: 2026-12-08. Status: **accepted**; implemented. Amends decision 5 of
docs/adr/2026-12-02-the-label-takes-a-message.md. Keeps that record's
rejection of a message thread, and Patchwork's lack of direct messages.

## Context

The first feature request came through the Label from a signed-in member.
The admin read it, built the change, and pressed the only button that
answered it, "Mark handled". The message left the waiting list, and the
member got a notification saying "Message read", which was all an answer
could say. The admin had something to tell them and nowhere to put it.

Decision 5 of the Label record said there is no answer inside Patchwork:
the admin answers at the address given, and a signed-in sender who gave
none is answered through the notification a resolved report sends. A
signed-in sender cannot give an address (their account is the way to
reach them), so for them that notification was the whole answer. The
record was right that the form must not become a mailbox between people.
It was wrong that a fixed sentence is enough of an answer.

## Decision

**1. Marking a message handled may carry a reply.** On a waiting message
from a signed-in sender, the Messages queue offers a reply box above the
two buttons. With text in it, Mark handled becomes "Send reply and mark
handled". `PATCH /api/v1/admin/label/messages/{id}` takes an optional
`reply` beside `action`: trimmed, at most 4000 characters, the same limit
as the message.

**2. The reply replaces "Message read".** It reaches the sender as
`label.reply`, titled "The people who run this quilt replied to your
message", with the reply as the body and a link to the Label. It does not
come as well as "Message read". Handled without a reply still sends
"Message read", unchanged.

**3. It can reach a mailbox.** `label.reply` is a registered type at high
priority, so email defaults on where the quilt has a mail relay and the
recipient keeps the switch. "Message read" never could, being in-app only.
A reply left in a bell nobody opens is the silence this exists to end.

**4. One answer, from the role, and no thread.** The notification is
signed by "the people who run this quilt" and names no admin, as the form
is addressed to the role (Label record, decision 4). The sender cannot
answer it. To say more they write through the Label again, which is a new
message in the queue. There is no second reply to one message: a handled
message is settled, as before.

**5. Where there is nobody to receive it, it is refused.** A reply with
`dismiss` is a 400, because dismissing tells nobody. So is a reply to a
message from someone signed out, who is still answered at the address
they gave, by the admin's own mail, or to one whose account has since
been deleted. A refused reply leaves the message waiting.

**6. The record keeps what was said, and the audit line does not.**
`label_messages.reply` stores the text, and the queue shows it under the
handled message. The audit line gains `replied: true|false` and never the
text. The reply travels in the sender's personal export with their
message, since it was written to them. Who answered still does not. The
table already stays behind in a seamrip.

## Not done

- **Replying to a signed-out sender by email from the quilt.** That would
  mean the quilt mailing an address a stranger typed, on an admin's say.
  That is reasonable, but it needs SMTP and its own thought about what the
  message carries. The admin's own mail still works.
- **A thread.** Still rejected, for the Label record's reason: it is
  direct messages by another name.
