# A notice and a reply take reactions

Date: 2026-12-08. Status: accepted; implemented. Amends docs/adr/081,
decision 2.

## Context

ADR 081 refused reactions on the noticeboard: a flat list without them cannot
grow a pile-on. In use, agreement arrives instead as a row of "+1" replies,
each of which notifies the participants (issue 554, from the survey in issue
548). The quiet way to agree was the loud one.

## Decision

- Notices and notice replies take reactions, with the same six emoji as
  proposal comments. Replies stay flat.
- The room's door is unchanged: active admins and members, a 404 for anybody
  else, an instance admin with no role there included.
- A reaction notifies nobody and is not audited.
- Counts only, marking the viewer's own. Who reacted is never listed.
- Reactions by somebody the viewer has blocked still count: a count that
  differs per reader says who was blocked and misstates the room.
- Reactions stay open when replies are off. The switch stops text.
- Account deletion keeps them with the record; the personal export carries
  the person's own; an admin seamrip carries them and a member seamrip never
  does, as with the rest of the noticeboard.

A post hidden by a block is different from a reaction by a blocked person: the
reads send the blocker an empty `reactions` list for it, as the page draws none.
