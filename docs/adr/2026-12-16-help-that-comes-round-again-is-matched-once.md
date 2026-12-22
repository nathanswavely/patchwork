# Help that comes round again is matched once, and a person says when

Date: 2026-12-16. Status: **proposed**; of it a patch's own setup is built
(decisions 2 and 3, the texts of 8 and the questions of 5), and asking to
volunteer (decision 4).
Amends
docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
which stays the base design: everything there holds unless a decision below
says otherwise. Applies docs/adr/093 (a notification follows an obligation
the person took on), docs/adr/081 (a room is checked in the handler),
docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md (one act may stand in
for the admins' approval) and
docs/adr/2026-09-18-the-default-should-match-the-assumption.md (a surface is
born closed).

## Context

A neighbor who also sits on Lancaster's city council asked whether an app
could help people ask for help shovelling snow. It is not a function of his
office and not a city program: it is a volunteer effort, and he and the
maintainer are its patch's first admins. The first record was written around
a church:
an organization that already has its members, taking single errands. A city
snow program differs from it in four ways.

- **It has no members on its first day.** It recruits strangers, so each step
  between a neighbor and a shovel is a step somebody drops out at.
- **It covers a city.** The few people who run it cannot review every request
  or know every volunteer. The work has to be divided by neighborhood.
- **The same help is needed again.** The same resident needs the same walk
  cleared each time it snows, and all of them need it on the same morning.
- **Every program writes its own rules.** Who may ask, what gets cleared and
  what each side signs differ from city to city.

The maintainer stated the principle this record is held to, now the first
line of Key Principles in CLAUDE.md: Patchwork does not solve the problems of
building a community, it makes the ways people have long solved them less
work. Each decision below keeps a person deciding what a person has always
decided.

What other programs report, from a search of city and volunteer snow
programs on 2026-12-16 (result summaries were read, not the pages, so the
figures are leads):

- **Volunteers run short everywhere.** One Denver-area program paused with
  over 300 residents listed and 30 volunteers. Two Ontario programs were
  dropped after recruitment kept failing. Several state that help is not
  guaranteed.
- **They match once for the season.** A volunteer is matched with a nearby
  resident and goes after each snowfall, usually within 24 to 48 hours.
- **They limit who may ask**, usually by age or disability.
- **Most have volunteers sign a release**, and several have residents sign
  one too.
- **Screening varies** from a paid background check to none, stated openly.

## Decision

**1. One organization answers, and it is a patch.** The snow program is a
patch with its own admins. It recruits its coordinators and volunteers and is
the one place a concern goes. A neighborhood group takes part by its people
joining that patch. This is the first record's design, and it is restated
because the alternatives were asked for: an app with nobody behind it, where
any neighbor is matched with any neighbor by distance, is refused. It has
nobody to tell a recipient who is coming.

**2. A patch may keep areas, and an area is a name on a list.** The patch's
admins write the list: Southeast, Cabbage Hill, West End. Nothing works out
an area from an address, and no boundary is drawn. A help request carries one
area, taken from the sign it was scanned from or chosen by the recipient, and
a coordinator may move a request that landed in the wrong one. The list
always ends with "Not sure", and such a request goes to the coordinators who
cover every area. A patch with no list has no areas and the first record
applies to it unchanged.

- A shape on a map was refused. It would take a full address from an
  anonymous person before anyone had agreed to help, on an instance that may
  have no gazetteer, and a neighborhood's edge is argued and not surveyed.
- The first record's "area line", shown to a volunteer before accepting, is
  the area's name and nothing finer.

**3. A coordinator's grant may name its areas.** A coordinator is still a
grant on one kind of help. Where the patch keeps areas the grant lists the
ones it covers, and the coordinator handles the requests, volunteers and
matches of those areas only. No second word is coined for an area's
coordinator.

**4. A kind of help may take its volunteers by asking.** The first record
has a member sign up and become eligible. A kind may instead be set so that a
person asks to volunteer, names their areas and answers that kind's
questions, and a coordinator of each named area answers for it. A person may
be approved for one area and still waiting on another.

- **The yes is to volunteering, never to joining.** A coordinator gains no
  power over the patch's membership or settings.
- **The yes carries membership.** A person who was not a member becomes one
  by the same answer, and the patch's admins are not asked again. It is the
  rule the invite link follows.
- **"Lend a hand" is a door on the patch's page beside Join**, for a person
  who is not a member. They are two doors because a coordinator answers one
  and the patch's admins the other. A form that branched between them would
  be deciding who has authority over the request inside a field.
- A member who later wants to volunteer still asks. The gate is on
  volunteering.
- **Asking is a switch on the kind, off until the patch's admins turn it
  on.** A first build took asks for every kind from the moment it was
  made, and a review showed what that meant: a door on the patch's page
  that no admin had chosen, and a coordinator who is only a member
  admitting a stranger to an invite-only patch. The maintainer kept the
  rule that a coordinator's yes admits, on every membership policy, and
  made the switch the admins' consent to it. The settings page says both
  consequences where the switch is: it puts "Lend a hand" on the patch's
  page, and a coordinator's yes makes that person a member.
- A decline stays on record, and asking for the same area again waits
  thirty days. Nobody answers their own ask but a patch admin. A banned,
  suspended or deleted person is never admitted by a yes.
- The recipient is told what is true: admitted by that area's coordinator,
  and which clearances the volunteer holds or that they hold none.

**5. A kind of help may ask a short list of questions.** The patch writes
them, they are plain text, and the answers are kept with the request to
volunteer and read by the coordinators who answer it. There is no branching
and no field types in the first version. The same mechanism for a request to
join an approval-required patch is wanted and is not decided here.

**6. A match is made once, by hand.** A match is a standing arrangement
between one recipient and one volunteer for one kind of help. A coordinator
of the recipient's area makes it. The software suggests nobody. It stands
until the season ends, either of the two steps back, or the coordinator makes
another. A single help request remains for a person who was never matched and
for the time a matched volunteer cannot come.

- A recipient who has asked and has no match is told so when they ask and
  whenever they look, never first on the morning it snows.
- A match holds the recipient's address for as long as it stands. The first
  record's thirty-day erasure runs from the day the match ends.
- A match ends with its season and is asked for again.

**7. A person says it snowed.** An occasion is one time a kind of help with
matches is needed. Any coordinator declares one for the areas their grant
names, and may give a time to be done by. Nothing else declares one: no weather
service is read.

- Each match in those areas is then waiting, done (marked by the
  volunteer, and the recipient may confirm), handed back by a volunteer who
  cannot come, or missed (marked by the recipient when nobody came).
- Whatever is not cleared by the time is with the area's coordinator, who
  sends it to another volunteer as a single request. This is the first
  record's rule that a request never goes quiet.
- Declaring an occasion notifies every matched volunteer in those areas. That
  is not a broadcast: each accepted a match, which is the obligation
  docs/adr/093 asks for.
- The bell and email carry it. A matched volunteer already knows it snowed,
  so the first record's Web Push is wanted only for the single request.
- In code it is a kind of help being needed, not snow. Leaves and a heat wave
  are the same shape.

**8. A program's rules are stated, a coordinator judges, and a patch may ask
for a recorded yes.** Each kind of help carries two texts its patch writes,
one for a person asking and one for a person volunteering: who it is for,
what will and will not be done, what is not promised, and any release the
patch wants. Each is shown before a person goes on. By default that is all:
a statement, with nothing recorded. A patch may turn on a recorded
agreement for a kind, and then each person accepts their side and the
acceptance is kept with its date and the version accepted. That is a second
signature, which docs/adr/040 did not allow, and it is permitted by
docs/adr/2026-12-16-a-signature-is-for-something-a-person-takes-on.md: it
restates nothing already signed, the whole text is on the page, and it is
about a task and not about belonging.

- The software checks nobody's age, disability or income and stores none of
  them. The coordinator who reads every request and admits every volunteer
  decides who qualifies.
- A text that changes does not reach back. The record shows which version a
  person accepted.
- Patchwork ships no release and gives no legal advice.
- **A person who does not use the site is not left out.** The first record
  already lets a coordinator enter a request for somebody who phoned or
  walked in, and that holds for asking for the winter too. A patch's admins
  may enter one as its coordinators may. Where a recorded agreement is on
  and the recipient cannot accept the text themselves, the coordinator or
  admin who read it to them records that they agreed, with their own name
  and the date on it. A recorded acceptance says who recorded it and is
  never shown as the recipient's own tap.
- **A request may be for nobody in particular.** Six people to staff an
  event, or a clean-up of a shared lot, is the patch's own request and names
  no person. Only those who may enter a request for somebody who phoned may
  enter one, and whoever coordinates it says whether it was done, as for a
  person with no account.

**9. A volunteer is an adult.** A kind's volunteer text says so. Anyone who
comes with a volunteer, their own teenager or a troop, is that adult's
business and is never in the system.

**10. Between patches, nothing passes yet.** Two patches may offer the same
help. Each has its own page, volunteers and matches, a person may belong to
both, and a declined request may carry a written referral, as the first
record has it. A handoff that moves a request to another patch with the
recipient's consent is the cross-patch feature to design next. A shared pool,
where one request is read by the coordinators of several patches, is refused:
it shows one person's address and need to every organization in it and
leaves nobody answerable.

**11. A sign is a plain link that names its area, and it opens both doors.**
A sign's code leads to the patch's help page with the area in the address,
and the page opens with that area chosen. There is no row for a sign:
nothing counts scans, nothing records which sign a request came from, and
there is nothing to turn off. What protects the public form is what the
first record put on it, not the sign. Patch Settings draws one code per
area beside the list of areas. A link naming an area the patch no longer
keeps opens on "Not sure".

- The page a sign opens offers "Ask for a hand" and "Lend a hand" together,
  with the area carried into either. The person reading a sign on their own
  street is the nearest volunteer that area has.
- A registered sign with its own token was refused. Which corner a request
  came from is finer than the area, and the short link's record already
  decided there are no per-link counts.

**12. A waiting list stays open, and a coordinator may close an area's door
for now.** Two moments, two answers.

- **Asking for the winter is never closed.** A recipient with no match is
  told so when they ask, and the help page says roughly how many in that
  area are waiting, in ranges. The list is the program's case for recruiting
  there, and "Lend a hand" is beside it.
- **Single requests may be closed, per area, by hand.** A coordinator closes
  the door for the areas their grant names. The page then says so in the
  patch's own words, with whatever the patch suggests instead, and still
  offers "Lend a hand". Nothing closes a door by a count and nothing reopens
  one on a timer: it shows on the coordinator's page until a person opens
  it. A closed door changes nothing for a recipient who is matched.

**13. On a request, a block keeps two people apart.** Where a recipient
has blocked a volunteer, or the volunteer the recipient, that volunteer is
never offered to a coordinator as someone to put on that request and cannot
be put on it. The coordinator is told nothing about why: the person is
simply not on the list. This narrows
docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md, which holds
that a block changes only what the blocker reads and never what the room
does. It is narrowed here, and only here, because what a request releases
to a volunteer is where somebody lives.

**14. A request always ends, and a volunteer holds its details only while
they are needed.** A request marked done closes after fourteen days if
nobody says otherwise, and until then the recipient may say it was not
done, which opens it again. A request whose recipient is banned, suspended
or gone, or whose patch is, is withdrawn and its volunteers told. A
volunteer stops being sent the name, the contact and the address once they
have marked their help done. A coordinator confirms only for a person with
no account, and never help they gave themselves.

- A patch that has moved still takes requests. Only its own members and
  coordinators can make one, and a moved patch's members keep every act
  they had (docs/adr/090). Asking to volunteer is refused there because a
  yes makes a new member, and a request makes nobody anything. The public
  help page, which lets people outside the patch ask, has to decide this
  again for them.

**15. Standing help is kept apart from single requests, and is built in one
piece.** A match, and a person waiting for one, are not single requests with
a flag on them. They have tables of their own.

- The two end differently. A single request closes and is erased thirty days
  later. A match stands for a season and its erasure runs from the day it
  ends. One table holding both would need every query over requests to say
  which it meant, which is what a sense check costs the proposals table
  (docs/adr/2026-12-07-a-sense-check-asks-and-decides-nothing.md).
- When a match is handed back or missed, the coordinator sends it on as a
  single request. That is a new single request, made and ended by the same
  code as any other, and the match only records that it was sent on.
- Matches and occasions are built and merged together. A match with no
  occasion does nothing, and building them apart would leave two pieces of
  code each half owning the request that a missed match becomes.
- The words for where a match stands on an occasion are waiting, done,
  handed back and missed. They say nothing about snow, so a round of
  wellness calls in a heat wave reads the same, and such a round may have
  no time to be done by.

## Words

Match and occasion were chosen over pairing and turnout. "Match" is what the
city programs already call it. "Occasion" is a working word for code and
docs, and a screen says "It snowed". Neither thing needs a noun in front of a
recipient or a volunteer. Area, match, occasion and the changes to
coordinator and volunteer are in CONTEXT.md.

The two texts of decision 8 are a kind's **guidelines**, the word volunteer
groups already use. On a screen they need no noun: one is headed "Before you
ask" and the other "Before you lend a hand", after the two doors. "Terms" is
a vote's frozen terms and the quilt's legal page, "rules" is governance's,
and "expectations" was tried and dropped as a manager's word for a text that
is mostly not about what is expected of the reader.

## Settled with the maintainer, and not design

- **The city's sidewalk deadline is left out of account.** The done-by time
  is the coordinator's and is not set against the ordinance.
- **Custody is accepted.** What the quilt holds is what people submitted to
  it themselves. An instance admin with no role is kept out of the room, and
  whoever operates the machine can still read its database, as with
  everything else on a quilt.
- **No counsel is involved**, since no office or agency runs it. The patch
  writes its own texts.

## Not decided here

- **Help that comes round on a calendar**, such as weekly tutoring, a meal
  train or a Saturday pantry route. It is not an occasion, which a person
  declares when the need arises. It wants a rule that makes dated requests,
  as a repeating event is a rule that makes events
  (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md),
  and is designed when it is needed.
- **Passing a request to another patch** is designed in
  docs/adr/2026-12-16-a-request-is-passed-to-another-patch-only-with-three-yeses.md.
- **Questions on a request to join a patch** are designed in
  docs/adr/2026-12-16-a-patch-may-ask-a-few-questions-at-its-door.md.

## Considered options

- **A separate product or a quilt of its own.** Rejected again, for the first
  record's reason and two more: the scarce thing is volunteers, and a new
  quilt starts with no accounts, and a handoff between two patches needs them
  on one quilt. The recipient's page already wears the patch and not the
  quilt.
- **Several organizations each owning an area**, with a front door passing
  requests between them. Rejected for the first winter. It needs the handoff
  designed first, and the program will start as one person and whoever they
  can recruit.
- **Open sign-up for volunteers.** Rejected. The person asking has just told
  a public form they cannot clear their own walk, and review of the request
  checks the recipient and not the volunteer.
- **A required background check.** Not required by the software. It costs
  money and days, and the first snow does not wait. It stays a clearance a
  patch may require.
- **Asking each time it snows as the main shape.** Rejected. It puts review,
  alerting and accepting in the worst hour, in every area at once, and asks a
  reluctant person to ask again each storm.
- **A weather service declaring the occasion.** Rejected. It is a new machine
  every instance would talk to, and whether a dusting counts is a judgement.
- **Fields that enforce eligibility.** Rejected. Patchwork would hold the
  age, disability and income of people with no account.
- **Volunteers under 18 as individuals.** Rejected. Patchwork would be the
  party sending a minor alone to an adult's home.

## Consequences

- The data model gains areas, the areas of a coordinator's and a volunteer's
  grant, a request to volunteer with its answers, a kind's questions and its
  two texts with their versions, acceptances, matches, occasions and one line
  per match per occasion. Each needs a seamrip decision
  (`TestEveryTableHasABoundaryDecision`); matches and acceptances hold the
  addresses and names of people who are not members and stay behind with the
  first record's recipients.
- A coordinator's yes is a new way to become a member. It joins every list a
  membership joins, `dropPatchTrust` among them.
- The first record's build order changes for a program of this shape:
  matches, occasions and asking to volunteer come before Web Push and before
  alerts to every eligible volunteer.
- The privacy policy's paragraph says a match keeps an address for a season.
- Capacity on the public help page counts recipients waiting for a match, in
  ranges, as the first record counts volunteers.
