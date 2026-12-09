# ADR: A room can read what its admins did to keep order

Date: 2026-12-08. Status: accepted. Builds on docs/adr/055 (the Record is
assembled, not stored) and docs/adr/081 (the noticeboard's room); applies
docs/adr/086 (deleted accounts) and the member-removal record
(docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md).
Issue #558.

## Context

The governance Record (docs/adr/055) shows what a patch decided. An admin's
direct acts of keeping order — removing or banning somebody, taking down a
notice, reply or comment, closing replies — are decisions too, but they were
written only to `audit_log`, which instance admins read and the room never
does. A removal that went to a vote has a proposal page; a removal an admin
made alone on an admin-decides patch left no trace the members could see.

## Decision

1. **A moderation log, assembled from `audit_log`.** `GET
   /api/v1/nodes/{slug}/moderation-log` reads the audit rows the acts already
   write and returns them newest first, cursor-paged like every list. No
   table, no write path, nothing to keep in step: it is the Record's method
   applied to a different set of rows.

2. **The room reads it, and nobody else.** Active admins and members of the
   patch. Never followers, never the public, never an instance admin holding
   no role there. Everybody else gets a 404, as the noticeboard answers, so
   the log's existence is not the caller's to learn.

3. **Its own page, not a section of the Record.** The Record can be public
   and federates; this never does either. The page lives in the patch
   workspace at `/patches/{slug}/moderation`, reached from the noticeboard,
   and sits under the noticeboard's tab.

4. **Which acts.** `membership.remove`, `membership.ban`,
   `membership.reinstate` (an admin lifting a ban), `membership.ban_ended`
   (the hourly sweep), `membership.interim_ban` and
   `membership.interim_ban_lifted`; `notice.delete`, `notice.reply_delete`,
   `notice.replies` (only closing, only on somebody else's notice),
   `notice.ai_label`; `comment.delete`. An author taking down their own
   notice, reply or comment, or closing replies on their own notice, is not
   moderation and is left out.

5. **Who is named.** A removal or ban names the person and the admin who
   acted: the room already knew the person was in it and can see they are
   gone. Anything taken down is listed without its author and without its
   text ("took down a reply"), because the point of taking it down was that
   the room stop reading it. A deleted comment links to its proposal, a
   closed thread to its notice.

   **An instance admin from outside is "an instance admin", never a name.**
   An instance admin who acted while holding no admin role in the patch is
   listed, so the room learns the act came from outside it, but the payload
   carries `by_instance_admin: true` and a null `actor`: no name, username,
   avatar, profile link or id. The instance admin roster is unpublished
   (docs/adr/023), and a patch's log must not become a route to it. Three
   writers can reach a patch's log this way: the escalated comment report's
   `remove_content`, `DeleteComment`, and the reinstate branch of
   `UpdateMember`. One who also holds an active admin role in the patch is
   named as a patch admin. The capacity is the audit line's
   `acting_without_role` mark (`internal/handler/audit_reach.go`), written
   when the act is, never derived from roles at read time, since roles change
   afterwards; the escalated report's removal gained the mark on 2026-12-08,
   and the other two already wrote it.

6. **Reports are not shown.** A reporter is never named, and neither is the
   fact that a report was made: an entry saying "removed after a report"
   points at whoever had been arguing with the author. A report the admins
   dismissed changed nothing in the room and is not an entry. What a report
   led to (a removal, closed replies, a label) appears as that act.

7. **A vote is linked, not repeated.** A removal or ban the members carried
   is listed with no admin and a link to its proposal, where the tally and
   the terms already live.

8. **A ban says whether it is over.** An entry is marked ended when an admin
   lifted it, the sweep lifted it, the vote that placed an interim ban
   settled, or its end has passed and the sweep has not yet run. A
   permanent ban on someone who later deleted their account is the one that
   reads as ongoing forever: deletion removes the membership row and writes
   no row ending the ban, and the log does not guess one.

9. **Names go through `displayNameExpr`.** A deleted account reads as
   "Deleted account" (docs/adr/086).

10. **The page states its earliest entry.** An empty or short log must not
    read as a spotless history: the log can only show what `audit_log` kept
    and could attribute.

## Attribution, and what is left out

Each row is attributed to a patch from its metadata `node_id` where the row
carries one, otherwise from the row it names. Some old rows cannot be:

- A direct removal, ban or lifted ban written before 2026-12-08 carried no
  `node_id`; it is attributed through the membership row, and account
  deletion deletes membership rows. Such an act on a person who has since
  deleted their account is left out.
- A reply taken down, or replies closed, before 2026-12-08 is attributed
  through the notice, so if the notice itself was later deleted it is left
  out.
- A comment deleted before 2026-12-08 carried no `author_id`, so an admin's
  removal cannot be told from an author deleting their own. Only those that
  came through a report are listed.

From 2026-12-08 those writers record `node_id` (and `comment.delete` and
`notice.replies` their `author_id`), a key added to the metadata and nothing
renamed or reshaped. The instance admin's audit-log page is unaffected.

Rows written before the capacity mark stay as they are: an older line by an
instance admin with no role in the patch (an escalated comment removal
before 2026-12-08, or a `membership.ban` from before the mark existed)
carries no `acting_without_role`, and the log names whoever acted, because
inferring the capacity from today's roles would be a guess about the past.

## Portability

Nothing new travels. `audit_log` stays behind in every seamrip ("instance
operations, not community data"), so a fork starts with an empty moderation
log. The personal export already carries a person's own audit rows, which for
an admin includes the acts they took.

## Consequences

- A new moderation act that should appear here must write an audit row
  carrying `node_id`, and be added to `moderationActions` in
  `internal/handler/moderation_log.go`.
- Demotions, suspensions of accounts by instance admins and join requests
  turned down are not in the log: the first is the Record's (seat changes),
  the second is not a patch's act, the third is an answer rather than order
  kept.
