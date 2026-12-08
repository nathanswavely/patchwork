# A person may go by another name in a patch

Date: 2026-12-08. Status: **accepted**; implemented. Builds on
docs/adr/006 (the member owns their membership's switches), docs/adr/013
(the username is chosen once and never changes), docs/adr/086 (a deleted
account is a tombstone and names are substituted in SQL), docs/adr/095
(a public patch is not a public roster) and docs/adr/002 and 089 (what a
seamrip carries). Answers GitHub issue 547 and the "server profile" row
of the survey in issue 548.

## Context

A person has one display name for the whole quilt. Somebody known by
their full name in a neighbourhood association and by a stage name in a
band has to pick one, and whichever they pick is wrong in the other room.

A name per patch is the familiar answer, and it is cheap to store. What
it costs is in what it could be taken to promise. Every name in the
product links to `/users/{username}`, and that page lists the person's
visible memberships. A second name could be read as a second identity,
and the product cannot deliver one: the governance record names people by
their acts, the username is in every link, and a patch's admins have to
be able to tell who they are dealing with.

There is also a plumbing fact. Around sixty queries produce a person's
name, and they all go through `displayNameExpr` because a hand-written
`COALESCE` leaks a retired handle (docs/adr/086). A second place a name
can live is a second way to get that wrong.

## Decision

**1. It is presentation, not a pseudonym.** A patch name changes the
words shown for a person inside one patch. It does not hide the account.
The name still links to `/users/{username}`, the username is shown beside
it on the member list, and that patch's admins, its members, and anyone
else who can read the surface can see which account it is in one click.
The control that sets it says so in its own words, beside the field. A
feature that kept two memberships from being linked would have to remove
the link, which collides with docs/adr/006 (one switch, both surfaces)
and with a record that names people by their acts. That is declined.

**2. It lives on the membership and the member sets it.**
`memberships.patch_name`, NULL when unset, and unset means the account's
display name exactly as before. Only an active member or admin holds one:
a follower is an observer and is not named in the room. It is set through
the route that already carries the member's own switch,
`PATCH /api/v1/users/me/memberships/{nodeId}`, as `patch_name` (an empty
string clears it). At most 50 characters, trimmed, inner whitespace
collapsed, no control characters.

**3. It ends with the membership.** When the row stops being an active
member or admin (leaving, removal, a ban, demotion to follower), the name
is cleared by a trigger on the table and not by each handler, because
there are many ways out of a patch and a name left on a `left` row would
come back the day the person rejoined. After that the person's past acts
in the patch read under their account name. So does every act of somebody
who was never a member.

**4. Where it is shown.** Wherever a person is named *as a participant in
that patch*:

- the member list and its search, and the pending and banned listings;
- the noticeboard: notices, replies, and the patch's own report queue;
- proposals of that patch: author, the person a proposal is about,
  comments, the voter list, candidates in an election;
- the governance Record and overview: who proposed, applied, declined or
  recorded, the council's seats, the admins, the designated successor,
  charter revision authors as the history view lists them;
- the patch's activity list, and who invited whom;
- notifications about something that happened in that patch, in the
  sentence that names who did it.

Who sees it follows the surface and nothing else: whoever can read the
surface reads the patch name on it, insider or not. Showing members one
name and outsiders another would make two readers of one public record
disagree about who signed it. The existing "Hidden member" substitution
(docs/adr/006) still wins wherever it applied: a hidden membership shows
neither name to somebody outside the room.

**5. Where it is not shown.** Anything about the account and not the
patch:

- the profile at `/users/{username}`, including its list of memberships.
  The profile is the account's page and reads the same from every patch.
  It does not list "also known as": that would publish, in one place,
  every name a person uses anywhere;
- account settings and the global bar;
- every instance-level surface: Admin → Users, the instance report
  queues, the Label, trust requests, claims, submissions, the audit log.
  A steward resolves a report to an account and reads the account's name;
- another patch. A name set in one patch appears in no other;
- quilt-wide lists that name people outside any patch (adder credit, tag
  suggestions, the trusted-contributor list of an unclaimed patch, whose
  holders are by definition not members);
- ActivityPub (decision 9).

**6. The username is unchanged.** It stays the one stable handle
(docs/adr/013): in every link, in every mention, beside the patch name on
the member list. A patch name eases some of the pressure immutable
usernames put on the name chosen at signup. It is not a rename and does
not replace a decision about one. The member search matches the patch
name, the account's display name and the username, so a reader finds a
person by the name they see and a member finds them by the one they know.

**7. One helper.** `patchNameExpr(alias, nodeExpr)` sits beside
`displayNameExpr` in `internal/handler/deleted_accounts.go` and is the
only place the rule is written: tombstone label first, then the patch
name of an active member or admin row in the named patch, then the
account's name. It is a correlated subquery, so a query gains no join and
loses no rows. Go code that writes a name into a sentence asks
`personNameIn(db, user, nodeID)`, the same rule for one person. A query
on a patch-scoped surface that calls `displayNameExpr` shows the account
name: wrong in the mild direction, and nothing leaks. The tombstone rule
keeps its place at the front of both, so a deleted account can never be
shown by a patch name, and account deletion deletes the memberships the
name lived on.

**8. Impersonation.** Four answers, the first of which is structural:

- the username beside the name on the member list, and the link on every
  name (decision 1);
- at write time a patch name is refused (409) when it equals, ignoring
  case, the patch name, account display name or username of another
  active member or admin of that patch, or one of the two labels the
  product itself uses for a person ("Deleted account", "Hidden member").
  This is checked when the name is set and not afterwards: somebody may
  later change their account name to match, and the username beside the
  name is what answers that;
- a patch's admins may **clear** a member's patch name, never set one:
  `PATCH /api/v1/nodes/{slug}/members/{userId}` with `patch_name: ""`.
  It is audited (`membership.patch_name_reset`) and the member is told.
  This is an admin's act on every decision method, because it changes
  what a person is called and nothing about whether they belong;
- no new report reason. Reporting a person already exists and reaches
  the stewards.

**9. It does not federate.** Memberships never federate (docs/adr/006),
and a patch name is a column on one. No ActivityPub object carries it. A
test holds `internal/ap` to that.

**10. Records that are written once.**

- A notification body is written when the thing happens and keeps the
  name that was true then, as it always has for the account name.
- A governance commit keeps the **account's** display name in its author
  line. Commits are handed out in clones (docs/adr/110) and outlive the
  membership; a patch name ends with it (decision 3). The history view in
  the app, which joins the live row, shows the patch name while there is
  one.
- An attestation's names are text somebody typed (docs/adr/052) and are
  untouched. The person who recorded it is named by the rule above.

**11. Seamrip and exports.** The name travels with its membership row,
in the admin seamrip and in a member seamrip wherever that row travels
(docs/adr/089's rule for `memberships` is unchanged, so a hidden
membership's name leaves only with somebody inside that room). A fork is
the community going on somewhere else, and its people should arrive
called what they were called. NULL on older archives. The personal export
lists it on each of the person's own memberships.

**12. What else may vary per patch: nothing.** The survey in issue 548
left "server profile (avatar, bio, pronouns per server)" to this record.

- **Avatar: declined.** A second face is what makes a second name a
  disguise, which decision 1 says this is not, and it doubles the
  impersonation surface the username beside the name is there to answer.
- **Bio: declined.** The bio is read on the profile, and the profile is
  not per patch (decision 5). A per-patch bio needs a per-patch person
  page, which is a second profile.
- **Pronouns: declined for now.** The account has no pronouns field, and
  a per-patch one should not arrive before it. If the account gains one,
  whether it may differ by patch is worth asking again: a person may be
  out in one room and not another, and that is a better reason than any
  for the name itself.
- A **title** ("Treasurer") is not part of this. It is the patch's word
  about a person, not the person's about themselves, and has its own
  record (issue 551).

## Consequences

- A reader who follows a stage name to the profile lands on a page under
  another name, with no line explaining it. That is the cost of decision
  5's refusal to list every name in one place, and the username in both
  places is what connects them.
- A patch-scoped query written with `displayNameExpr` instead of
  `patchNameExpr` compiles and passes. It shows the account name where
  the room expected the patch name. A test lists the patch-scoped files
  and fails when one of them names a person without the patch helper.
- The uniqueness check is a courtesy at write time, not an invariant.
  Two members can end up with the same shown name, as two accounts
  always could.
- The trigger is the second in the schema. It is there because the rule
  is about the row's state and not about any one handler's intent.

## Not decided

- Whether an instance may turn the feature off.
- Whether a patch's admins may turn it off for their patch.
- A history of the names a member has used in a patch.
