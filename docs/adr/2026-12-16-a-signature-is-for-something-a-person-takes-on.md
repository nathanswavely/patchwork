# A signature is for something a person takes on

Date: 2026-12-16. Status: accepted as a design boundary. Nothing is built
on it yet.
Amends one sentence of docs/adr/040 and keeps the rest.

## Context

docs/adr/040 settled where a person signs and where they are only shown
something. It was written about onboarding: the intro card, Welcome, the
join sheet, the setup checklist. It stated its conclusion as a count,
"there is exactly one signature in the system: account creation", and
added that no per-surface consent is recorded.

The count does not survive help requests
(docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md), which
were not in view when it was written:

- **A recipient may have no account**, so the one signature does not reach
  them.
- **Volunteering is a specific undertaking with physical risk.** The
  account agreement covers conduct on the site and says nothing of
  clearing ice at a stranger's home.
- **Organizations already have people sign a form for this.** The project's
  first principle is to make that method less work, and the count forbids
  it.

The record's reasons were narrower than its count, and they are sound.
Signing the same agreement twice "is consent theater, and theater trains
dismissal". A joiner would be agreeing to charters that are "largely
unreadable until after acceptance". And "joining must not be more
contractual than founding".

## Decision

**The count is replaced by its reasons, applied as tests.** A patch may ask
a person for a recorded agreement only when all three hold:

1. **It is not something they already signed.** Nothing restates the
   account agreement or the lining.
2. **They can read the whole of it at the moment they agree.** No text
   behind a door the agreement itself opens.
3. **It is about a specific thing they are taking on, and not about
   belonging.** A task, a risk, a duty with an end. Never membership,
   following, or being present.

**Everything docs/adr/040 decided still follows.** The Welcome checkbox
fails the first test. A signature at join over members-only charters fails
the second. Joining a patch fails the third, so the join sheet stays a
statement with nothing ticked. Account creation is still the one signature
every account holder has made.

**Shown is still the default.** A text is a statement unless its patch
turns a recorded agreement on for it, and what is recorded is the person,
the date and the version of the text they agreed to. An agreement recorded
by somebody else for a person who does not use the site says who recorded
it.

**Answers to questions are not a signature.** A patch asking an applicant
or a volunteer a few questions is asking for information, and this record
does not govern it.

## Considered options

- **Keep the count and carve an exception for help requests.** Rejected. One
  exception now and another next year, and the sentence stops being
  believed.
- **Drop the restriction**, so a patch may require an agreement anywhere,
  joining included. Rejected. A box ticked to belong makes membership read
  as terms of service, which is the register docs/adr/040 refused.

## Consequences

- A kind of help's text passes all three and may carry a recorded
  agreement, for a volunteer and for a recipient.
- A new surface that wants a recorded agreement states in its record how it
  meets each test.
- Each recorded agreement is a row about a person. It joins account
  deletion, the personal export and the seamrip boundary when it is built.
