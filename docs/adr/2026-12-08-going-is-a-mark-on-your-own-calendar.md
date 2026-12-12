# ADR: Going is a mark on your own calendar

Date: 2026-12-08. Status: accepted. Amends decision 6 of docs/adr/093
("There is no RSVP"); applies docs/adr/002, 024, 086, 089, 115,
docs/adr/2026-09-18-a-hidden-membership-does-not-place.md and
docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md.

## Context

Issue 555, from the survey of what a Discord server offers (issue 548).
Patchwork keeps no record of who plans to come to anything. A host cannot
tell whether five people or fifty are expected, and a person has nowhere
to keep the list of what they mean to go to unless they follow every
patch that hosts it.

docs/adr/093 decision 6 refused this outright: an RSVP "would put the
first row in this schema asserting that a named person intends to be at a
place at a time — the row this project would least like to be holding."
That sentence is still right about the row. What it did not weigh is that
the two things people want from it, a personal list and a head count,
need the row and need nobody to read it. The harm in an attendance record
is the list: who will be where on which night, readable by a host, a
room, an admin, a stalker with a role. A list is easier never to expose
than to protect, so this record builds the feature without one.

It is also still not an RSVP. An RSVP answers an invitation, and
Patchwork still has no invitations and no way to find a person (docs/adr/
006). Nothing here is a reply to anybody.

## Decision

**1. A signed-in person who can read an event may say they are going, and
take it back.** `PUT /api/v1/events/{id}/going` and `DELETE` of the same
path. "Can read" is `canReadEvent`, the one rule every event read asks
(tier, then the patch's follower ceiling). The event must be published
(`status = 'active'`) and must not have ended: a mark on last month's
show is a record of where somebody was, with no use to anyone. Anything
the caller cannot read is a 404, the same answer `GET` gives. Taking a
mark back always answers the same way, whether or not there was one and
whether or not the event exists, so the verb cannot be used to ask.

**2. It puts the event on their own calendar.** `GET /api/v1/events?
scope=my` and the personal ICS feed (`/api/v1/feeds/{secret}/events.ics`)
carry an event the person marked even when they hold no relationship with
its patch, as long as they can still read it. It does not put the patch
on their quilt or their map: those list patches a person joined or
follows, and going to one night is neither.

**3. Nobody sees names.** There is no endpoint, for any role, that returns
who is going to an event: not the host, not the room, not a co-host, not
an instance admin. The mark writes **no audit-log line**, for the reason a
block writes none: instance admins read that log, and a line per mark
would be the list by another route. The person who runs the database can
read the table, as they can everything else, and the privacy policy says
so.

**4. The host side reads the exact number.** "Host side" means an admin
of the event's own patch, or an admin of a co-host patch whose confirmed
link carries edit rights (the owner shared the pen, so they are planning
the night too). `GET /api/v1/events/{id}` answers them `going_count`, the
number of people who say they are going, from zero up. An instance admin
holding neither role gets nothing (docs/adr/115), and neither does the
member who posted the event: a count is for whoever answers for the
room, and on an unclaimed patch nobody does yet.

This replaces the first draft of this decision, which sent three bands:
`none`, "a few" for one or two marks, and a number only from three,
because on a small event an exact 1 points at a person to anyone who
knows who was asked. Nathan decided the exact number from one up (2026-
12-09): a host planning a small night needs to know whether it is one
person or two, and a number is not a name. The consequence is accepted
and stated plainly: **with one mark a host knows exactly one person is
going, and on a small event may guess who.** So the promise this record
makes is about names and lists (3), not about the number, and the page
and the privacy policy say that instead of "nobody can see that you are
going".

A count can also move while somebody watches it. That is inherent in a
number and is why it is not public (5).

**5. The count is not public.** Nobody else is sent `going` or
`going_count` at all. A public number on a public event is a popularity
score, which this project keeps declining (no per-link counts, no ranks),
and on a members-only event it is a statement about a small named group.

**6. The viewer learns only their own state.** `viewer_going` on
`GET /api/v1/events/{id}` and on each row of `GET /api/v1/events`, false
for a signed-out reader.

**7. It never federates.** It is not an ActivityPub `Join`, nothing is
delivered, and nothing about it appears on any actor, outbox or feed
another server reads.

**8. It notifies nobody.** Not the host, not the person. There is no
event reminder to ride on: docs/adr/093 deleted them and that stands. The
calendar the person subscribed to is the reminder.

**9. It does not feed placement affinity.** The scores on
`GET /api/v1/nodes/tree` are public and unnormalized, so a term that
moves by a fixed amount when one person acts tells a watcher that
somebody just acted, and on a small patch who
(docs/adr/2026-09-18-a-hidden-membership-does-not-place.md). A mark that
no person may read cannot be allowed to move a number everybody can. The
existing "shared event participation" term reads `events.created_by` and
is untouched.

**10. On a repeating event it is one date.** A date is an ordinary
`events` row, and the mark is on the row. A series edit that rewrites a
date in place keeps the mark, because the row keeps its id; a date that
is deleted takes its marks with it, since no row stands for that night
any more. The one delete where the night goes on is a duplicate absorbed
into the event it duplicated (docs/adr/032): there the marks are carried
to the surviving event in the same transaction as the delete.

**11. A mark the person can no longer read stops counting and stops
showing.** If the event's tier later closes it to them, or they leave the
patch, every read applies the reading rule at read time: the event leaves
their calendar and their feed, and they leave the host's count. The row
stays, so the mark returns if the door reopens, and they can still take
it back. A suspended account reads nothing, so its mark is not counted
while the suspension stands. The personal export follows the same rule
for what it names: every mark travels, and an event's title and time
only while `GET /api/v1/events/{id}` would still answer the person.

**12. On another quilt it stays a doorway** (docs/adr/024). A remote
patch card offers no Going control; the person says so on that quilt,
where the event lives and its host can count them.

**13. Marks are not kept.** The hourly pass deletes a mark 30 days after
its event ended, which is as far back as the personal feed reaches.
After that the host's count for that night is gone too. Deleting an
event deletes its marks.

**14. The rows are the person's.** `event_going` is purged on account
deletion by name (the tombstone of docs/adr/086 means a cascade never
fires), is in the personal export as `events_going`, and stays behind in
both the admin and the member seamrip: a fork has no use for where the
old quilt's people meant to be, and carrying it would be the list
leaving the building.

**15. The word is "going".** Not RSVP (no invitation), not "interested"
(a softer word for the same row, and it reads as a like button).

## Consequences

- docs/adr/093 decision 6 now reads as amended: there is still no RSVP,
  no invitation, and no attendance record; there is a mark nobody is
  named by and a count for the hosts.
- The default privacy policy said "There is no RSVP on this site and no
  record of whether you went to anything." The second half is still true
  and the first needed a sentence about the mark; the comment in
  `personal_export.go` saying there was nothing to export is replaced by
  the section.
- A host on a small event sees "1" and may guess who. That is the price
  of a number small enough to plan with, and the page and the privacy
  policy tell the person so before they mark anything.
- **Accepted, after review: a host's own mark counts.** Hosts are not
  taken out of the count. A number names nobody, a host needs a small
  number that is useful, and a count moving by one is not a list. (When
  this was first accepted the count was banded; with the exact number of
  decision 4 the same reasoning holds and there is no band to defeat.)
- **Accepted, after review: the count follows who can read the event.**
  A host who narrows an event's tier, or removes or bans a person, and
  reads the count again can tell whether it moved. The same is true when
  an account is suspended. This was weighed against decision 11 and the
  page's wording, and it stands: what a host reads is still a number,
  and counting people the event is now closed to would be the worse
  error.
- A count is a number of marks, not of people who will arrive. The page
  says "say they are going".
- The personal feed and `scope=my` now have a second way in besides a
  membership, so the two queries are no longer one JOIN.

## Not built

- Names for the host, opt-in or otherwise. If it is ever wanted it is a
  new record, and the person would have to choose it per event.
- A public count, capacity, waitlists, "maybe".
- A page listing everything a person is going to. My Quilt's events and
  the feed are that list.
