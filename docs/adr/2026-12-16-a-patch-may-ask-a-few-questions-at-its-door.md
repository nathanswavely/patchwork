# A patch may ask a few questions at its door

Date: 2026-12-16. Status: **proposed**, not built.
Amends docs/adr/040, whose join sheet carries "one optional intro message to
the admins", and the glossary's "a field, never a questionnaire". Follows
docs/adr/2026-12-16-a-signature-is-for-something-a-person-takes-on.md, which
says answers to questions are not a signature. Shares a mechanism with
decision 5 of
docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md.

## Context

A person asking to join an approval-required patch may write one optional
message. It is a note to the door: read by that patch's admins and set to
nothing the moment the request is answered, whether the person is admitted,
turned down or withdraws.

Admins deciding a request often want the same two or three things from
everyone: how the person heard of the group, who they know there, what they
hope to do. One free message gets those answers from some applicants and
not others, and the admins write back to ask. The maintainer named
questions on a membership request as a feature worth having on its own,
while designing how a snow program takes volunteers.

## Decision

**1. An approval-required patch may write a short list of questions for its
join sheet.** At most five, plain text, each marked required or not. They
are asked on the join sheet where the one message is asked today, and the
message stays below them as an optional last field. A patch with no
questions is exactly as it is now. An open patch asks none: nobody reads
the answers.

**2. The answers are still a note to the door.** They are read by whoever
answers the request and by nobody else, and they are erased when the
request is answered, as the message is: on admission, on a no, and on
withdrawal. Nothing about how a person answered is kept on their
membership.

- Keeping them was refused. It builds a file on every member, read years
  later by admins who were not there when it was asked.
- A request keeps the questions as they were asked, so an admin never reads
  an answer beside a question that has since been reworded.

**3. No branching, no field types.** One list, asked of everyone, answered
in plain text. A question that changes which questions follow is where a
short list becomes a form builder. Where the path changes who answers and
what a person becomes, as volunteering does, it is a separate door and not
a branch.

**4. A way in that skips approval skips the questions.** An invite link and
an emailed invitation admit without the admins being asked, so there is
nobody for the answers to go to.

**5. A kind of help's questions are the same mechanism with a different
life.** A volunteer's answers are kept for as long as they volunteer for
that kind, because a coordinator making a match needs them in January as
much as on the day they were given. The volunteer can read and change them,
and they go when the volunteering ends.

## Words

The glossary's **join sheet** entry changes from "a field, never a
questionnaire" to a few questions the patch writes and the one message.
"Application form" and "membership form" stay avoided: it is still a sheet
a person reads on the way in, with a few questions on it.

## Considered options

- **Leave it at one message.** Rejected. Admins ask the same things by
  message afterwards, which is the handoff this removes.
- **Questions on an open patch**, kept as a member's introduction. Rejected
  here. That is a profile within a patch, a different feature with its own
  questions about who reads it.
- **A question that must be answered yes**, as a way to have a joiner
  agree to something. Not prevented and not a record: the answer is erased
  with the rest, and a patch that wants a recorded agreement at join is
  refused one by the signature record's third test.

## Consequences

- The questions are the patch's configuration and travel in a seamrip with
  it. Answers are on a pending request and stay behind, as the message
  does.
- An answer is the applicant's own until it is erased, so it is in their
  personal export while the request is open, and account deletion clears
  it.
- A withdrawn or rejected request clears the answers on the same writes
  that clear `join_message` today. A new way to answer a request has to
  clear both.
