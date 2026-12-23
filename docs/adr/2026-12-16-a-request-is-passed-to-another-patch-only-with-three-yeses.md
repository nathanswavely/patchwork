# A request is passed to another patch only with three yeses

Date: 2026-12-16. Status: **proposed**, not built. Amended 2026-12-22 in
decisions 1, 3 and 5, to take two steps out of every pass once a time bank
was designed on top of it
(docs/adr/2026-12-22-a-patch-may-keep-hours-and-the-hours-decide-nothing.md);
what each replaced is under Considered options.
Designs the piece two records left open: "asking another patch" in
docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md
and decision 10 of
docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md. Applies
docs/adr/032 (a claim on another patch takes two consents) and
docs/adr/2026-09-18-the-default-should-match-the-assumption.md (a surface is
born closed).

## Context

Two patches on one quilt may offer the same help. A snow patch has nobody
free downtown, and a neighborhood group there has volunteers. Today the only
thing that passes between them is a written referral on a declined request:
the recipient is told the other patch's name and asks there themselves. That
stays, and moves nothing.

Passing the request itself moves a person's name, contact and address from
one organization to another. Three parties have a say in that: the patch
being asked to take on work, the recipient whose details move, and the
admins of both patches, who are agreeing that their groups work together at
all. The maintainer asked that setting this up be close to frictionless: a
coordinator should find the other patch at the moment they need it, and the
agreement between the two should be made then, around a real request.

A shared pool, where one request is read by the coordinators of several
patches at once, was refused in the second record and is not revisited.

## Decision

**1. Two patches pass requests under one arrangement, and each says what it
will take.** An arrangement says that two patches may pass help requests to
each other. It works both ways, is made by the admins of both patches, and
either side may end it. There is one between any two patches. Each side's
admins say what their own patch will take under it: any help, or the kinds
of their own they name, so a patch may still take snow from another and
nothing else. Either side may change its own answer later without asking
the other, since it only ever says what that patch is willing to receive.

- The two patches' kinds are never mapped to each other. A request that
  arrives is filed by the coordinator who takes it under one of their own
  patch's kinds, as a person does when a neighbor asks for something in
  their own words.
- A request can be offered to a patch only where that patch takes any help
  or names a kind; which of its kinds is the receiving coordinator's call.

**2. A coordinator picks from a list, and picking starts what is missing.**
A coordinator with a request they cannot fill sees the patches it could go
to: those with an arrangement first, then those open to being asked, each
marked as which. Picking one without an arrangement starts one.

- **A patch whose help door is open to anyone is listed.** Its help page is
  already public, so the list says nothing new.
- **A patch that serves only its members is listed by its own switch**,
  "other patches may ask to pass us requests", off until its admins turn it
  on.
- **A private patch is never listed.**

**3. Starting an arrangement asks both sets of admins at once.** The
coordinator's pick is not the patch's word: a coordinator holds a grant on
one kind of help and no power over the patch. The pick sends one ask to the
admins of both patches, and the arrangement is made when each side has said
yes, in either order. Where the coordinator is an admin of their own patch,
their side is answered by the pick.

- The other patch's admins are told which patch is asking, that it works
  both ways, and that a request is waiting, with its kind and area and
  nothing about the person. Their yes says what their patch will take: any
  help, or kinds they pick from their own list. The asking side's admins
  answer the same question for theirs.
- A no ends it and tells nobody but the asking patch. The same patch is not
  asked again for a while, as a declined trust request is not.

**4. A request waiting on an arrangement stays the first patch's in full.**
It is open on its coordinators' page as before and may be given to one of
their own volunteers at any time. The intended pass is a note on it. Nothing
about the recipient has left. If it is filled or closed first, the note is
dropped and the arrangement carries on without it. When the arrangement is
made, the waiting request becomes an offer without anyone sending it again.
It is not moved by the arrangement being made.

**5. Nothing moves before the second patch says yes, and the recipient may
give their yes when they ask.** An offer shows the second patch's
coordinators what a volunteer sees before accepting: the kind, the time,
the description and the area. The recipient's name, contact and address
move only once a coordinator there has said they can take it and the
recipient has agreed. There are two moments the recipient may agree.

- **On the form, when asking.** Where the patch has arrangements, the form
  carries one line naming those patches: "If nobody here can, may we ask
  Gallery Row or the Southeast Neighbors?" It is unticked, it is for this
  request only, and the person may change it on their request until it has
  moved. With that yes given, the request moves when the second patch's
  coordinator says they can take it, and the recipient is told where it
  went and by whom, not asked again.
- **Afterwards, as before.** Where the line was left unticked, or the patch
  the coordinator picks was not named on the form (its arrangement was made
  later), the recipient is asked once the second patch has said yes. They
  answer on their private link, or a coordinator who asked them records
  that they agreed, under the coordinator's own name and date.
- A request a coordinator took down for somebody who phoned has no form:
  the coordinator asks them and records the answer the same way.
- A no, or no answer, leaves the request with the first patch. Nothing moves
  on silence.
- The yes on the form is not a standing choice (docs/adr/083). Nothing is
  remembered for the person's next request, and no setting anywhere says
  "always".

**6. After a pass the first patch keeps one line.** The kind of help, the
dates, the patch it went to and who passed it. The recipient's name, contact
and address are erased from the first patch when the request moves, not
thirty days later.

- The recipient's private link keeps working and shows the second patch's
  name and where the request stands there.
- The recipient accepts the second patch's own text before it acts, in the
  same two ways.
- The request is the second patch's from then on. If it cannot be filled
  there it returns to that patch's coordinators, never to the first patch.
  It may be passed again under an arrangement of the second patch's own,
  with the recipient asked again.

## Words

An **arrangement** is the standing agreement between two patches. To **pass**
a request is to move it under one. A **referral** is the written pointer on a
declined request, which moves nothing. "Handoff", "transfer" and "escalate"
are avoided: the first two say nothing of consent and the third implies one
patch stands above another. These join CONTEXT.md with this record.

## Considered options

- **Any patch may be sent an offer.** Rejected. An offer is work arriving on
  another group's desk, and docs/adr/032 already holds that a claim on
  another patch never lands without that patch's hand on it.
- **An arrangement set up ahead of time, in settings, before any request.**
  The first proposal, replaced at the maintainer's direction. It asks two
  groups to agree in the abstract; picking from a list makes the agreement
  when there is a reason for it.
- **The waiting request moves by itself once the arrangement is made.**
  Rejected. Two patches agreeing to work together is not the second patch
  accepting this request, and is not the recipient agreeing to their details
  moving.
- **Parking the request until the arrangement is made.** Rejected. A parked
  request has nobody responsible for it, which the first record forbids.
- **The coordinator's pick as the patch's ask.** Rejected. It would have a
  coordinator speak for the whole patch.
- **Own admins first, then the other patch.** Rejected for speed. The slower
  side would hold up both.
- **The recipient asked before the second patch, as a separate step.**
  Rejected. It is a second errand for a person who has only just asked, and
  about a group that may then decline. The line on the form is not that
  step: it is one more answer in the act of asking, it names the patches,
  and the details still wait for the second patch's yes.
- **An arrangement per kind of help.** The first version of decision 1,
  replaced on 2026-12-22. Two patches that exchange many kinds of help
  would have needed an arrangement for each, and each would have tied one
  patch's kind to another's when the two lists never line up.
- **The recipient asked only after the second patch's yes.** The first
  version of decision 5, replaced on 2026-12-22. It made every pass a round
  trip to the person, who had usually already said they did not mind who
  came.
- **A standing yes on the person's account.** Rejected (docs/adr/083). A
  person's details would move to a patch arranged after they last looked.
- **Listing every patch with help turned on.** Rejected. A patch that serves
  its members has not told the quilt it takes requests.
- **Both patches keep the details for thirty days.** Rejected. The recipient
  agreed to their details moving, not to two copies.

## Consequences

- New rows: arrangements with what each side takes, their pending asks, and
  offers. A request gains the patches its recipient agreed to on the form. The line a first
  patch keeps is its request row with the personal columns emptied and the
  destination named. Each needs a seamrip decision; an arrangement is the
  two patches' working agreement and travels only if both do.
- An ask and an offer each ring the admins or coordinators they are for and
  nobody else. Neither carries a name, contact or address.
- `TestEveryMutatingRouteRefusesAStranger` gains a row for each new route,
  and a coordinator of one patch is a stranger to the other on every one.
- It works only between patches on one quilt. Across quilts it is a
  federation question and is not asked here.
