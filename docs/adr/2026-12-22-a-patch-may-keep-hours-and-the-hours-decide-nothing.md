# A patch may keep hours, and the hours decide nothing

Date: 2026-12-22. Status: **proposed**, not built.
Builds on
docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md
and docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md, and
amends the first on two points: its decision 11 (a volunteer's record gains
hours) and its decision 17 (what outlives erasure). Applies docs/adr/049 (no
setting nothing enforces), docs/adr/093 (a notification follows an obligation
the person took on), docs/adr/086 (erase the person, keep the acts),
docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md (a list, never a
number) and docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md
(counts, never names).

## Context

The maintainer asked whether a time bank makes sense as a function of
Patchwork: members give each other hours of help, each hour given is an hour
they may ask for, and every hour is worth the same. He asked for the version
least likely to fizzle, held to the first Key Principle (ease the method, do
not replace it), with the coordinator's work made easy, and asked that a
separate open source tool beside Patchwork be weighed honestly. He asked for
the questions to be answered here and not put to him, so every decision below
is a recommendation he has not yet read.

What a search on 2026-12-21 found. Two papers were read in full; the rest are
abstracts, summaries or journalism and are leads.

- **Most members of a time bank barely trade, and that is normal.** Across
  six English time banks, 40% of members made at least one exchange in a
  year, and each bank had about 51 active people whatever its roll said
  (Naughton-Doe, Cameron and Carpenter 2021,
  https://eprints.whiterose.ac.uk/id/eprint/165739/1/hsc.13166.pdf). In one
  Maine time bank 28% of members logged a single hour in four years and 48%
  ever traded with only one other person (Collom 2012,
  https://www.ijccr.net/article/download/9148/8898/25122).
- **The hard part is asking, not owing.** Members gave far more than they
  received and brokers struggled to get hours used; one called it "timebank
  constipation" and made up errands to keep things moving. At the Maine bank
  only 13% of members owed anything when it closed.
- **Most hours are group work and work for the organization.** One-to-one
  help was under a quarter of hours in the English study and 5% or less at
  three of the six. Nearly half the Maine bank's hours were events and
  helping the bank itself.
- **A person does the matching, and when their pay ends the bank closes.**
  Every English case had a paid broker. The Maine bank closed when its host
  ran out of grant money. Three of the six English banks had closed by 2020
  and two of the survivors had dropped one-to-one help.
- **The two banks that kept one-to-one help alive** were paid for by their
  host with no targets to hit, and took a relaxed view of risk. The four
  with outside targets drifted to supervised group activity.
- **What brokers say eats their time** is safeguarding paperwork (checks,
  references, going along to a first meeting), matching by hand, and getting
  people to ask. Nobody quoted complained of chasing people to log hours.
- **The record is always an undercount.** People stop logging once they are
  friends, and one network founder calls that the bank succeeding. A
  practitioner estimate, with no survey behind it, is that half of members
  do not log regularly.
- **The banking words may put people off.** One field study (abstract only)
  found the metaphor itself discouraged taking part and recommended designs
  that avoid "debt and neediness".
- **There is no standard to conform to.** Credit Commons is in beta with no
  named deployment. What every package stores is the same row: date, who
  gave, who received, hours, kind. TimeOverflow and Komunitin are maintained
  and AGPL.

Not found: a time bank that dropped balances and was studied afterwards, or
any study isolating the claim that the credit matters as permission to ask.
That claim rests on one member's quote and on practitioners.

What the codebase already holds. A patch with help set up has coordinators
by kind and area, volunteers approved by a coordinator, requests a member
makes or a coordinator takes down, a request for the patch itself with up to
twenty hands and several dates, and a both-sides ending (given, then
confirmed, or confirmed by the sweep after fourteen days). The first record
already shows a coordinator a volunteer's count of requests answered. What a
time bank adds to that is a duration and somewhere to read it.

## Decision

**1. It is built into Patchwork, and the time bank is a patch.** A patch
turns it on for kinds of its own help. There is no quilt-wide bank: it would have no
coordinator, and an instance admin with no role is kept out of every help
room. A separate tool is refused, for the third time and for the same
reason: it would rebuild the patch, the membership ladder, the coordinators,
the volunteers and the request's privacy rules, and then need a sign-in
handoff and a sync that Patchwork does not have and would have to guard. Two
maintained open source time banks already exist; a third would be a worse
one. A patch that already runs TimeOverflow or hOurworld links to it from
its page, which works today.

**2. Hours are a setting on a kind of help, and there is no second
feature.** A time bank is "Lend a hand" with hours kept: the same requests,
coordinators, volunteers and tab, and no page of its own. `help_kinds.hours`
is `off`, `given` or `exchanged`, and a kind is born `off`.

- `off`: help freely given with nothing counted, which is what "Lend a
  hand" is today.
- `given`: how long help took is recorded, a volunteer sees their own hours,
  and the patch sees its totals. This is for any volunteer effort, the snow
  program included, and is the whole of what a grant report asks for.
- `exchanged`: the same, and a member also sees the hours they have
  received. This is the time bank.

It sits on the kind, beside who may ask and whether volunteers ask, because
one patch may do both things: clear walks for neighbors who are not members
and count nothing, and run an exchange among its members. A first draft put
it on the patch and would have made that patch choose. `given` and
`exchanged` are two values because the second is not always kind: a care
team that keeps hours to thank its volunteers should not show a member who
is ill a running figure of what was done for them. A person's figures add up
only the kinds that keep them.

**3. Hours are said in the tap that already exists.** Marking help given
asks "About how long?" with four quick answers and a field. It is stored as
minutes on the volunteer's row for that request. It may be left out, and
unsaid is unsaid, never zero and never a guess. The person the help was for
confirms as they do now, and the fourteen-day sweep still closes what nobody
answers, hours included. Nothing reminds anybody to log.

**4. A coordinator records hours for several people in one act.** Group
work is where most hours are, so the coordinator's "this was done" on the
patch's own request takes one figure for everybody on it, which they may
change per person. A coordinator may also mark help given, with its hours,
for a volunteer who told them by phone. Either is recorded as entered by the
coordinator and is never shown as the volunteer's own tap. A coordinator may
correct a figure afterwards; a correction after confirmation tells the two
people.

**5. There is no balance, and nothing is stored but minutes.** Hours given
and hours received are added up when read. So there is no starting
allowance, no limit, no transfer, no gift of hours to another person and no
community pot. Each of those exists in a time bank to work around a balance
that gates something, and here nothing is gated. A pot's real job, letting
somebody receive who cannot give, is the coordinator saying yes.

**6. The hours decide nothing.** No request is refused, delayed, reordered
or labelled by anybody's hours, and no page tells a person what they have
"left". The coordinator reads the figures and decides, as they decide
everything else. This is also what removes the reason to cheat: two friends
who invent hours for each other gain nothing, so nobody has to police it.

**7. An hour is an hour.** No kind of help counts for more. Hours are never
priced, never turned into anything and never owed. This keeps the first
record's "no money" whole, and Patchwork says nothing about tax or benefits.

**8. Two figures, never a net, and never the banking words.** Under
`exchanged` a member's own page says "You have given 14 hours and received
3." It never subtracts, and no screen says balance, credit, debt, earn or
spend. The setting's help text says once that this is how a time bank works,
so a person looking for one finds it.

**9. A person's hours are theirs and the coordinators'.** The person reads
their own. The patch's coordinators and admins read each person's, in the
help room and nowhere else. A recipient with no account has no figure. The
patch's total may be shown on its page by a switch that is off until its
admins turn it on. Nothing ranks people, names a top giver, marks a
milestone or shows one member another's hours. This extends the first
record's decision 11 from a count to a count and hours; "no scores" stands.

**10. The coordinator's page is where the work goes.** Four things, all
facts already held, with no free-text file on a person:

- **On the list of people to put on a request**: each candidate's hours in
  the last ninety days and when they last helped, so the coordinator can
  spare the few who are always asked. The list is not sorted by it. Sorting
  is the coordinator's click.
- **Three lists for the phone calls a broker makes**: people who have given
  and never asked, people approved who have not been on anything in ninety
  days, and (under `exchanged`) people who have received and not yet given.
  The software contacts nobody on them (docs/adr/093). The first list is the
  answer to "timebank constipation", and it is a person who rings.
- **One page per person** in the help room: what they said they can do and
  where, their clearances, their hours, and the contact items they share
  into the patch.
- **A report for any dates**: hours, requests, people who gave and people
  who received, by kind and by area, with no names, and a CSV of the rows
  (date, who gave, who received, minutes, kind) for the coordinators' own
  use. That row is the nearest thing to a standard there is.

**11. What a person can do is asked with the kind's own questions.** A time
bank's directory of skills is not a new list. A patch makes a kind such as
"Anything else" whose question is "What could you do for a neighbor?", and
coordinators search volunteers by the words in their answers. What a person
could use a hand with is asked at the door
(docs/adr/2026-12-16-a-patch-may-ask-a-few-questions-at-its-door.md). There
is no members' marketplace of posts: the noticeboard is where a member says
"does anyone have a ladder".

**12. The hours outlive the request's details, and each side is told so
first.** The thirty-day erasure empties what it empties now. The minutes
stay with the record the first record already keeps (the kind, the dates,
who went), and under `exchanged` so does whose account it was for, member
of that patch or not. Where a
kind keeps hours, its "Before you ask" and "Before you lend a hand" each carry
one fixed line saying so, above the patch's own text. A deleted account's
hours stay in the patch's totals under the tombstone and leave every list
of people.

**13. The record is an undercount and says so.** The report is headed with
that sentence. People who have become friends stop logging, and that is the
thing working.

**14. Help two members arranged themselves is recorded afterwards, later.**
Either says who helped whom, when and for how long; the other confirms. It
is a request born `given`, so it ends by the one state file like any other.
One the other person never answers goes to a coordinator and is never
closed by the sweep, because no coordinator ever read it. It is built last:
one-to-one help is the smallest share of hours and the share people log
least.

**15. Hours are counted once, where the help was given, and a person's own
figures add up across patches.** A request passed to another patch
(docs/adr/2026-12-16-a-request-is-passed-to-another-patch-only-with-three-yeses.md)
is that patch's from then on, and so are its hours: the volunteer gave them
there and the person received them there. Because nothing is a balance,
nothing is owed between two patches and nothing is settled.

- **A person's own page adds up every patch on the quilt.** It is their own
  information and needs no agreement between anybody. It says which patch
  each part came from.
- **Coordinators read their own patch's hours and no other's.** After a pass
  the first patch has erased the person from that request, so its
  coordinators are not shown hours received elsewhere.
- **Two patches may share hours under their arrangement.** A switch on the
  arrangement, off until the admins of both turn it on. Each patch's
  coordinators then read, for their own members only, the totals those
  members gave and received in the other patch: two figures, with no kind,
  date or request behind them. Where it is on, the fixed line of decision
  12 says so, naming the other patch. Ending the arrangement ends it.
- Hours never pass between quilts and never federate.

## Build order

1. **`given`.** The setting, the question on the given tap, the coordinator
   entering for a group and for a volunteer who phoned, a person's own
   hours, the candidate figures, the report and its CSV.
2. **`exchanged`**, with the received figure, the three lists and the
   person's page. Built when a patch with a named coordinator asks to run a
   time bank, and not before.
3. **Help already given** (decision 14).

## What this will not do

- **Pay the coordinator.** That is what closes time banks, and software does
  not touch it. The most it does is cut their hours and give them the report
  a funder asks for. A time bank on Patchwork should start inside a group
  that already meets and already has somebody willing to do the matching.
- **Make a market.** Expect a few dozen active people and most hours in
  group work, and count that as working.
- **Save the coordinator the most time.** By what brokers report, that is
  safeguarding paperwork, which is the first record's clearances (its step
  4, not built), and matching by hand. Clearances would do more for a
  coordinator than hours will, and should not wait on this.

## Considered options

- **A stored balance with a limit.** Rejected. Debt was not what failed
  anywhere that was measured, a limit is the software deciding who
  qualifies, and it gives a reason to invent hours.
- **A community pot, starting hours, giving hours to someone else.**
  Rejected with the balance they serve.
- **One mode.** Rejected for the care team in decision 2.
- **The setting on the patch.** The first draft, replaced: a patch that
  both serves the street and runs an exchange would have had to pick one.
- **A net figure.** Rejected. A minus sign beside a name is the "debt and
  neediness" the one study of the metaphor warns about.
- **Reminders to log, statements, milestones.** Rejected by docs/adr/093,
  and because chasing the record mistakes it for the point.
- **Sorting candidates by who has given least.** Rejected. It is the
  software suggesting who goes.
- **A coordinator's notes on a person.** Rejected. A private file about a
  member that the member cannot read is not something a patch's room should
  hold; what is shown is what the person wrote.
- **Volunteers with no account.** Rejected. The volunteer's account is what
  the recipient is told about who is coming. A coordinator logging for a
  member who does not use the site covers the real case.
- **Conforming to Credit Commons or ValueFlows.** Not now. Neither is in use
  anywhere named. The CSV row is the seam, and it costs nothing to keep.
- **A separate tool.** Decision 1.

## Not decided here

- **Hours on a match.** When matches and occasions are built, each time a
  match is marked done is help given and takes the same question.
- **Whether hours travel in a seamrip.** They stay behind for now, since
  they are read from request rows that stay behind. The cost is real: a
  forked time bank starts its record again. A travelling summary would be a
  second copy of the truth, so this waits for a patch that needs it.

## Consequences

- One column on `help_kinds` and one on `help_request_helpers`, a switch on
  `nodes` for showing the patch's total, and no new table. The minutes are written by `help_request_state.go` alone.
- Who reads a person's hours is a leg of the help room, so it is decided in
  `internal/handler/help_room.go`, a Tier 1 file, and its pull request
  carries a reviewer guide.
- The first record's decision 17 is amended: minutes, and under `exchanged`
  the member a request was for, are among what the record keeps.
- The personal export gains the person's own hours, given and received.
- The privacy policy's help paragraph says a patch may keep how long help
  took, who reads it, and that it outlives the request's details.
- The coordinators' lists and the report are paged and join
  `web/src/test/paged-endpoints.json`.
- CONTEXT.md gains **Hours**.
