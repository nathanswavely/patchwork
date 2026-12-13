# An event may say it is paid

Date: 2026-12-09. Status: accepted. Builds one value of the proposed
docs/adr/2026-11-02-an-event-says-what-it-costs-and-who-can-get-in.md and
departs from it on feeds (decision 4). Applies docs/adr/049,
docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md (nothing is answered
by silence), the insert-only rule of
docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md
and docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md.
Issue #580.

## Context

A reader of the events list wants to see free or paid at a glance. Events
had no such field. The nearest thing was `event_url`, the event's own page
out on the web, which is often where tickets are and says nothing about
whether there are any.

The owner decided yes, a field, accepting that it will be empty most of
the time: most events on a young quilt are imported, and a feed rarely
says.

The issue sketched three answers, free, paid and unsaid, and that was
built first: a three-way question on the form and `free` in the API and
the CSV. The owner cut it down the same day, in two steps. The form became
one "Paid event" checkbox, and then `free` left the API and the CSV as
well. This record describes what shipped.

## Decision

**1. One optional statement: this is a paid event.** `events.admission` is
`paid` or NULL. NULL means nobody said. **It never means free**, and no
surface reads it that way. The API field is `admission`; it is `null` on an
event that does not say and is never left out of a payload.

**2. The form asks with one checkbox, "Paid event".** Ticked stores
`paid`. Unticked stores NULL, which is why there is no `free`: a checkbox
has two states, and an untouched one must not make a claim. A three-way
question could say "free" honestly, but it asked every organizer to answer
something most of them would skip, for a word the owner judged not worth
the control.

**3. No price, no currency.** An amount is more than one column can hold
honestly: door versus advance, tiers, a sliding scale, and a currency on a
white-label quilt that may not be the reader's. It is also the fact about
an event that changes most often. The amount stays where it already is, in
the description and on the event's own page, which is why the event page
shows "Paid" beside that link.

**4. A person states it, at every door a person writes an event through.**

- `POST /api/v1/events` and `PATCH /api/v1/events/{id}` accept
  `admission`. On a PATCH, absent keeps the stored answer and `null` or
  `""` takes it back to unsaid. Anything but `paid` is a 400, `free`
  included. A suggestion may carry it, and a co-host with edit rights may
  set or clear it: it is a fact about the event, unlike `visibility`,
  which is about the owning patch's room.
- The spreadsheet door takes an optional `admission` column: `paid`, or a
  blank cell for unsaid. A column called "price" or "cost" is not read,
  and neither is a description.
- A repeating event's template carries it to every date
  (`event_series.admission`). A series edit reaches the dates that still
  follow the series; a date edited on its own keeps what it had; "this and
  later dates" hands the template's answer to the new series.

**5. An importer never says.** The sync writes nothing to the column on
insert and never touches it afterwards, the way it treats the tier. The
parsers' `Item` has no field for it, and a test fails if one appears. A
positive `offers.price` in a feed is a stronger statement than a zero, and
the proposed 2026-11-02 record already declined to let it fill `paid`
"until somebody shows a feed that gets it right". That still holds.

An imported event is read-only until it is detached (docs/adr/031), so it
cannot be marked by hand either. An unclaimed venue's imported calendar
therefore says nothing, which is accurate.

**6. Shown only when said, and only on the event's page.** The event
page says "Paid" beside the event's own link. An event that does not say
shows no word, and a value a client does not recognize shows none either.
No list row says it and neither does the events embed
(docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md). Both
were built, a pill through `EventRowFacts` and one on the embed row, and
the owner cut them the next day: it is a detail of one event, read by
somebody already looking at that event. List rows still carry `admission`
on the wire.

**7. It travels with the row.** A fact about the event, so both seamrips
and the personal export carry it. An archive written before the column
imports as unsaid.

**8. Not in the feeds or in federation.** iCalendar has no property for
it, an RSS item has none, and ActivityPub's Event has none. Writing "Paid"
into a description, as the AI label is written into federated content, was
considered and left out: the description is the author's text. The
proposed 2026-11-02 record left both alone for the same reason.

**9. A word in a text column, with no CHECK.** `admission = 'paid'` and
not a boolean `is_paid`, because the proposed record names this column and
more values for it (`free`, `donation`, `notaflof`). If any of them is
ever wanted, it is a value added in Go
(`internal/handler/event_admission.go`, the one place the set is written)
and not a migration: a CHECK added by `ALTER TABLE` can only be widened by
rebuilding `events`. A client must treat a value it does not know as
unsaid.

## Considered options

- **Free, paid and unsaid**, as a three-way question. Built and withdrawn,
  decision 2.
- **A checkbox whose unticked state means free.** Rejected: every
  untouched form would claim the event costs nothing, and a person plans
  around that.
- **A price field.** Rejected, decision 3.
- **Infer it** from a title, a description, or a feed's price. Rejected:
  an inferred answer is a claim nobody made.
- **The full proposed set now** (`donation`, `notaflof`, age, setting,
  access). Not this change. The wider record stays proposed.

## Consequences

- One migration adds `admission` to `events` and `event_series`. Every
  existing event is unsaid.
- The field will be empty most of the time. That is the accepted cost of
  not guessing.
- A reader cannot tell a free event from one that did not say. The reader
  who asked for "free at a glance" gets half of it: "Paid" where somebody
  said so. A free event says so in its title or description, as before.
- There is no filter. One that matched stated answers could only be "hide
  paid events", which is not the same list as "free events".
- A patch has no "usual answer" (decision 3 of the proposed record), so a
  venue whose shows are all ticketed ticks the box on each event or once
  on a series.

## For client developers

- Events carry `admission`: `"paid"` or `null`. It is on
  `GET /api/v1/events` rows, `GET /api/v1/events/{id}`, the responses of
  `POST` and `PATCH`, `GET /api/v1/event-series/{id}`, and both event
  submission queues. Always present, `null` when unsaid. `null` does not
  mean free. Treat any other value as unsaid: later releases may add
  values.
- `POST /api/v1/events` and `PATCH /api/v1/events/{id}` accept `admission`
  (`"paid"`, `null` or `""`). On a PATCH, a key left out keeps the stored
  answer; `null` or `""` clears it. Any other value is a 400. A client
  that edits an event by sending back what it loaded should send
  `admission` back too.
- `PATCH /api/v1/event-series/{id}` accepts it the same way, and
  `POST /api/v1/events` with `repeat` carries it to every date.
- `POST /api/v1/nodes/{slug}/events/bulk` accepts an optional `admission`
  on each row; `""` or absent is unsaid.
- Not client-breaking: nothing is required, and a client that never sends
  the field leaves it unsaid on create and unchanged on edit.
- It is not in the ICS or RSS feeds and not in ActivityPub objects.
