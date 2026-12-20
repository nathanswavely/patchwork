# A list row may say it repeats

Date: 2026-12-09. Status: accepted. Amends
docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md
on one point: what a list is told about a series. Applies docs/adr/049 and
docs/adr/031. Issue #578.

## Context

The repeating-event record made a series invisible to every list on
purpose. Its dates are ordinary `events` rows, so no list, count, cursor,
feed or map had to learn a concept, and its client section says of
`series_id` and `repeat`: "Lists do not carry either."

That left a reader of the events list unable to tell a weekly night from a
one-off. A weekly open mic is thirteen rows that look like thirteen
separate events, and the question a reader asked for at a glance, "is this
a regular thing?", could only be answered by opening one.

## Decision

**1. A list row carries `repeats`, and nothing else about the rule.**
`GET /api/v1/events` adds, on a row that is a date of a series:

```json
"repeats": { "freq": "weekly", "interval": 1 }
```

`freq` is `weekly` or `monthly`; both monthly shapes read as `monthly`.
`interval` is every N weeks or months and is always at least 1. The field
is absent on every other row.

**2. The earlier record's line still holds.** A list carries no
`series_id` and no `repeat`. `repeats` has no weekdays, no ordinal and no
last date, so a list still cannot address a rule or rebuild one, and a
series still has no existence a list has to count, page or filter by.
Nothing about how lists work changed: this is one more column read from a
row the list already returns. The amendment is to the sentence "no surface
learns a new concept", which is now "no surface learns one it has to
compute with".

**3. Only a rule a patch wrote, and only while the date follows it.** The
field is read from the row's own `series_id`:

- An imported event never has one. A feed's RRULE was expanded by the
  importer and is not kept, so there is no rule to state, and a row never
  guesses one from a title, a cadence or the retired `recurrence` word
  (docs/adr/101).
- A date edited or deleted on its own left its series (decision 7 of the
  earlier record) and says nothing.
- A date kept after its series ended is an ordinary event and says
  nothing.

**4. The row says how often, not which day.** "Repeats weekly", "Repeats
every 2 weeks", "Repeats monthly". The row already shows its own date, and
"on the second Tuesday" is the event page's sentence
(`describeRepeat`). The words are drawn by one component,
`EventRowFacts`, on the events list, a patch's events page, the patch
page's glimpse, My Quilt's "Coming up" and the remote patch card.

## Considered options

- **Send `series_id` and let the client group rows.** Rejected: it hands
  every list reader an address for machinery that 404s for most of them
  (decision 10), and grouping is the virtual-series concept the earlier
  record chose not to build.
- **Send the whole `repeat` rule.** Rejected as more than a row says, and
  it would make the rule's shape a list contract.
- **A bare `repeats: true`.** Rejected: "weekly" and "monthly" are the two
  words the reader asked for.
- **Say it of imported events whose feed had an RRULE.** Rejected. The
  importer keeps occurrences, not the rule, and an exception in the feed
  would make the word wrong on exactly the date that differs.

## Consequences

- The last date of a series with an `until` still says it repeats, as do
  the dates before it. It follows the rule; the rule just has an end.
- Search results in the finder and the next-event line on Discover's patch
  cards are not event rows and say nothing.
- A remote quilt on an older release sends no `repeats`, so its rows on a
  remote patch card and in a blended list say nothing, which is the safe
  reading.

## For client developers

- `GET /api/v1/events` rows may carry `repeats`: `{"freq": "weekly" |
  "monthly", "interval": N}`, N ≥ 1. Absent on an event that follows no
  series. Read-only; it is not accepted on any write. Not client-breaking:
  a client that ignores it behaves as before.
- Lists still carry no `series_id` and no `repeat`; `GET
  /api/v1/events/{id}` is unchanged and remains where the full rule is
  read.
