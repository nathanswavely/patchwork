# A report nobody answers goes up a step

Date: 2026-12-02. Status: **accepted**; implemented (migration
`20261203T045748_report_escalation.sql`). Extends docs/adr/081 (decision 2,
tool 3: reports go to the room's stewards) to proposal comments, and adds
the one escalation 081 could not have.

## Context

A comment under a proposal cannot be reported. `CreateReport` accepts a
node, an event, a user, a notice, a reply and a proposal
(`internal/handler/reports.go`), and `CommentThread` has no report control.
It is the one text a follower may write (docs/adr/050) that the public can
read, and the only remedy is that its author or a patch admin deletes it.

Two more facts shaped the answer. A report to the instance queue notifies
nobody: `CreateReport` rings a bell only when the report has a room, so a
report about a person waits for a steward to open the admin panel. And
docs/adr/081 sent noticeboard reports to the patch's admins for a reason
that does not apply here: an instance admin cannot read a members-only
room. A proposal's comments follow the proposal, and where the proposal is
public a steward can read exactly what was reported.

## Decision

**1. A proposal comment can be reported, by anyone who can read it.** The
check is the one the proposal's own report uses
(`canReadGovernanceRecord`), not membership of the room.

**2. The report goes to the patch's admins.** They hold the delete tool
for comments already, and they know the people. It lands in the patch's
queue beside notice and reply reports and rings the same bell. The queue's
actions for a comment are `dismiss` and `remove`.

**3. A comment report unanswered for 24 hours also goes to the stewards.**
It appears in the instance queue and rings the instance admins' bell. The
patch's admins can still answer it, and whoever acts first settles it. The
stewards' actions are the same two.

**4. Noticeboard reports do not escalate.** The stewards cannot read that
room, and a queue that quotes the room is the room (docs/adr/081). The
route from a noticeboard to the stewards stays what it was: report the
person.

**5. A report to the instance queue rings the stewards' bell**, as a room
report has rung its admins' since docs/adr/081.

**6. Taking the comment down answers its report.** The ordinary way an
admin answers a bad comment is the Delete button on the thread, and an
author may withdraw their own. Either resolves every pending report on the
comment and on the replies the delete takes with it. Left pending, the
report would point at nothing and go up a step a day later, telling every
steward that nobody had answered a report the patch already had. The sweep
also resolves any report whose comment is gone some other way before it
escalates anything.

**7. An admin does not answer a report about their own comment.** They
could dismiss it, and a dismissed report never goes up a step, so the
person the report is about would be the one who ended it. They are also not
shown who reported them, who may be somebody outside the room. Another
admin answers it; on a patch with one admin, nobody does, and the step up
in decision 3 is exactly what that patch needs. The same holds for a
steward whose own comment reaches the instance queue.

**8. Reporting has a limit, and a repeat is the same report.** Every
report rings the bell of whoever answers it, by email too by default,
and a comment report rings two sets of people a day apart. One open report
per person per thing: filing it again while it waits answers with the open
one and rings nobody. Beyond that an account may file ten, then one more
every six minutes, which lets somebody report every message in a pile-on
and keeps a script from mailing the stewards on demand.

## Consequences

- `comment` joins the entity types; a comment report carries its patch's
  `node_id`. `ListReports` shows a patch-routed row once it is marked
  escalated, and only for comments.
- A sweep beside `SweepProposals` marks the reports that have waited.
- Two notification types: a report reached the instance queue, and a
  comment report was escalated.
- The report dialog gains a noun. The web and the iOS app each grow a
  Report control on a comment.
