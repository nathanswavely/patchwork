# An act the instance role let through says so

Date: 2026-10-20. Status: **accepted, implemented.** Applies docs/adr/115 while
its implementation waits (issue #286).

## Context

docs/adr/115 decided that an instance admin's reach into a patch is custody,
not rank, and deferred removing the reach until the reference instance has
claimed patches run by people other than its operator. It named the cost of
waiting plainly: the status quo is "an undocumented break-glass". An instance
admin holding no role in a patch could rename it, rewrite its charters, drop
its events or change who runs it, and the audit entry was the same one the
patch's own admin would have written. `node.update` recorded the field names
and nothing else.

The trigger has not been met, so the reach stays. What does not have to stay
is the silence.

## Decision

**Every audit entry for an act on a patch says when the instance role is what
let it through.** The entry's metadata carries `"acting_without_role": true`
when the actor is an instance admin who does not hold the standing that act
otherwise requires in that patch: admin for an admin's act, the member/admin
standing for a direct publish, any role (or a follower's permission) for a
comment. An act on the actor's own event, comment or proposal is theirs and
is not marked where being its author is what allows it: deleting your own
event, editing or withdrawing your own proposal. Editing an event you created
on a patch you hold no role in is not one of those, because an adopted event
is the patch's (docs/adr/026), so that edit is marked.

- **Absent, never false.** Every other entry keeps its existing shape (an
  entry with no detail is still `{}`), and a query for the reach is a query
  for the key.
- **Custody is marked too.** Reviewing an unclaimed patch's queue, entering
  the contact address its intro goes to, and restoring a vacated patch's
  admin are acts ADR 115 keeps, and they are still the
  instance role acting. The mark says what let the act through, not whether
  ADR 115 approves of it.
- **Asked before the act.** `UpdateMember` can seat the caller as an admin of
  the patch they were reaching into. Asking afterwards would record the reach
  as the standing it had just created.
- **One predicate.** `actingWithoutRole` (`internal/handler/audit_reach.go`)
  is the only place the question is answered. It refuses and allows nothing,
  and it is declared in `instance_admin_reach.go` as `reachRecordsIt`.
  `actingWithoutRoleOrGrant` beside it is the same question for the doors a
  trust grant also opens (below), and adds nothing but that.

### A trust grant counts only when somebody else gave it

Some doors onto an unclaimed patch open to a trusted contributor as well as
to its admins: posting straight to its calendar, the CSV upload, its event
sources, the link handshake and the programs that ride on it, editing an
event you created there, and the contact address its intro goes to. An
instance admin can hold that grant too, and then the grant alone would have
let the act through.

**An instance admin is not marked on such a door when they hold a per-patch
grant for that patch that somebody else gave them**
(`node_trusted_contributors.granted_by` is not the holder). A grant they gave
themselves keeps the mark, and so does the quilt-wide flag
(`users.trusted_contributor`), which records nobody who gave it.

The reason is that a self-given grant would launder the mark. Nothing stops an
instance admin granting trust to themselves (`GrantTrustedPatch` has no check
that the target is somebody else, and a trust request they filed is one they
can approve), so exempting every grant would let the role write its own
excuse: grant, then act unmarked, which is the silence this ADR exists to end.
A grant from a second person is real vouching, the same standing an ordinary
trusted contributor acts on, whose entries were never marked. On a quilt with
one instance admin every grant they hold is their own, so everything they do
on these doors stays marked. That is intended.

The exemption applies only where the grant is a door. Renaming an unclaimed
patch, its charters or its members are not acts a grant allows, so there the
question stays `actingWithoutRole`. And it changes no permission: who may post,
upload, attach or link is exactly what it was.

The sites that built their metadata by string concatenation now go through
`LogAuditEventJSON`. A feed URL, a crosswalk name key or a hold decision that
contained a quote could write an entry that was not JSON at all.

### The guard

`cmd/patchwork`'s `TestEveryRouteAnInstanceAdminReachesIsDeclared` already
walks every route as an instance admin holding no role. It now also requires
every audit entry that caller writes to carry the mark, unless the action is
about no patch (`auditAboutNoPatch`: today only the instance invite link). An
entry written on a new reaching route without the mark fails the build. The
walk's patch is a claimed one, so custody of unclaimed patches is pinned by
handler tests beside `TestAnActTheInstanceRoleLetThroughSaysSo` rather than by
the walk.
`TestAnActTheInstanceRoleLetThroughSaysSo` checks the other direction: the
patch's own admin, and an instance admin who is also the patch's admin, are
never marked.

## Consequences

**Who can see the mark is unchanged.** The audit log is `AdminRequired`, so
the mark reaches the instance admins (shown in the admin panel's audit view
as raw metadata) and, through the personal export, the person who acted. It
does not reach the patch. The governance record reads a few audit rows
(council changes, seat counts) into fixed fields and never passes the mark
through, though it does name the person who made a council change. Whether a patch should see
what the instance role did inside it is docs/adr/091's question, and it stays
open.

**It records only what is audited.** Reads are not audited, so an instance
admin reading a members-only charter or a closed governance record leaves no
entry, marked or otherwise. A few writes keep no audit entry at all (a
feed's manual sync, offer dismissal). Removing the reach is #286. This ADR
only makes the writes that are recorded honest about how they happened.

**When #286 lands the mark does not go away.** Custody of unclaimed and
vacated patches remains, and archiving remains. Those acts still go through
on the instance role, and their entries should keep saying so.

## Considered options for trust grants

- **Exempt any grant.** Rejected: an instance admin can grant themselves, so
  the mark would become optional for exactly the person it records.
- **Never exempt an instance admin.** Rejected: on a quilt with several
  admins, one vouched for on a patch by another is acting on the same standing
  an ordinary trusted contributor has, and marking it would make the mark mean
  "has the role" rather than "the role is what let it through".
- **Refuse self-grants in `GrantTrustedPatch` (and self-approval in
  `DecideTrustRequest`).** Not done here, since this ADR changes no
  permission. It is a reasonable follow-up: it would close the route the
  exemption rule works around, and the rule would still be right after it.
