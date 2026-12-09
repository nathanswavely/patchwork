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
string clears it). At most 50 characters after the cleaning decision 8
describes.

**3. It ends with the membership.** When the row stops being an active
member or admin (leaving, removal, a ban, demotion to follower), the name
is cleared by a trigger on the table and not by each handler, because
there are many ways out of a patch and a name left on a `left` row would
come back the day the person rejoined. After that the person's past acts
in the patch read under their account name. So does every act of somebody
who was never a member.

One way out is not an ending yet. A removal proposal may open with an
interim ban (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md):
the person is held out while the members vote, and a vote that does not
carry puts them "back as you were". So a row banned while such a proposal
is open keeps its name, and the room goes on reading that name on what the
person already wrote, the removal proposal included. If the vote carries,
the ban or removal it writes is an ending like any other and clears it.

**4. Where it is shown.** Wherever a person is named *as a participant in
that patch*:

- the member list and its search, and the pending and banned listings;
- the noticeboard: notices, replies, and the patch's own report queue;
- proposals of that patch: author, the person a proposal is about,
  comments, the voter list, candidates in an election;
- the governance Record and overview: who proposed, applied, declined or
  recorded, the council's seats, the admins, the designated successor,
  and the author of each revision of a proposal;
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

**8. Impersonation.** Five answers, the first of which is structural:

- the username beside the name on the member list, and the link on every
  name (decision 1);
- a name is cleaned before it is stored or compared. It is normalized
  (NFKC), so a fullwidth or mathematical-alphabet letter becomes the
  plain one it looks like. Characters that draw nothing are dropped: the
  Unicode format characters (zero-width space and joiners, the word
  joiner, the byte order mark, the soft hyphen, the direction overrides),
  variation selectors, the Hangul fillers and the blank braille cell.
  Every kind of whitespace becomes a single space, and control and
  private-use characters are refused. What is stored is what is drawn.
  The cost is that a zero-width non-joiner a Persian name legitimately
  carries, and the joiner inside a compound emoji, are dropped too;
- at write time a patch name is refused when, compared after that
  cleaning, with case folded over the whole of Unicode (in Go:
  SQLite's `NOCASE` folds ASCII only) and with every space taken out, it
  equals the patch name, account display name or username of another
  member or admin of that patch (409), or the patch's own name (409,
  with a message of its own that says so), or one of the words the
  product itself uses: "Deleted account", "Hidden member", "admin",
  "member", "follower" (400). The comparison ignores spacing because
  cleaning drops an invisible character where it stands: a zero-width
  space put where the space was leaves "SuperOrganizer", which is "Super
  Organizer" to anybody reading a list. It runs both ways, so "Mary Ann"
  is refused beside a "MaryAnn". Only the comparison does this; the name
  stored keeps the spaces its owner typed. A title's check against the
  three role words ignores spacing the same way. Punctuation is not
  folded: "Super-Organizer" is a different name. This is checked when
  the name is set and not afterwards: somebody may later change their account name to match, and
  the username beside the name is what answers that;
- **what is not caught:** a lookalike from another script, such as a
  Cyrillic "а" standing in for a Latin "a". Catching it needs the Unicode
  confusables table, which is not a dependency here and is not added for
  this. The username beside the name is the answer to it too;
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
  membership; a patch name ends with it (decision 3). A charter's history
  view in the app lists those commits, so it shows the account's name
  too. It is the one patch surface that does.
- An attestation's names are stored text on a public record
  (docs/adr/052). Where one is filled in for a linked member it is the
  **account's** name, for the same reason as the commit: the text
  outlives the membership, a later reset and the trigger. The person who
  recorded the attestation is read from the live row and is named by the
  rule above.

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
  record (issue 551). One rule about it is recorded below, because it
  was decided in the review of this one.

## Decided on review

A review of the first build left two questions open. Both were answered
the same day and both are built.

**13. The link and the handle are on every surface, not only the member
lists.** Decision 1 says the name links to the profile and the username
sits beside it. The first build did that on the two member lists and
drew a bare name everywhere else, so the sentence beside the field was
true in two places. Now every payload that names a participant in a
patch carries three things: the name shown (`patchNameExpr`), the
username (`usernameExpr`, blank for a deleted account) and the name the
person set for this patch (`ownPatchNameExpr`, blank when they set
none). One component, `PersonName`, draws them: the name is always a
link to the profile, and the handle is shown beside it when the name is
one of this patch's, as the member lists show it. A person going by
their account's name gets the link and no handle, because the name
already says who they are. One place draws the name as plain text with
the handle and no link: the proposal list, where the whole card is
already a link to the proposal and a link inside a link would go two
places. The proposal's page carries the link.

Where: the author of a proposal comment and its replies, a notice and
its replies, a proposal (in the list and on its page) and each of its
revisions; whoever a nomination or a removal is about; each voter; each
candidate in an election; each seat's holder. Fields: `author_username`
and `author_patch_name` beside `author_name` or `author_display_name`,
`target_user_username` and `target_user_patch_name` beside
`target_user_name`, and `patch_name` beside `display_name` on voters,
candidates and seats.

Two rules ride along. A ballot or a seat withheld from a reader outside
the room (docs/adr/006) loses the patch name with the handle, because a
name somebody chose for the room names them as surely as the handle
does. And a hidden member who writes a proposal or a comment on a public
record was already named there by their account; the link now makes the
account one click away, which is what decision 1 always said.

Where the name is still plain text: the governance Record and the
activity list, which are sentences built on the server; attestations,
which store the name they were recorded with (decision 10); the charter
history, which shows the account name from git; and notifications and
emails. The Record's entries link to the proposal, where the name is a
link.

**14. What the uniqueness check does not cover, now that the handle is
beside every name.** Decision 8 checks a patch name when it is set. Three
later ways to the same collision are deliberately not refused:

- an account changes its display name to one a co-member already goes by
  in a shared patch;
- a person joins a patch where somebody already goes by their account's
  name;
- a patch is renamed to a name one of its members goes by.

A refusal at any of these would let one member's choice in one patch
block another person's account name, a newcomer's joining or the
patch's own name, which is more power than a courtesy check should
hand anybody. With the handle shown beside every patch name and the
name always linking to the account, two people who read alike are told
apart at a glance, and a patch's admins can clear a name that is being
used to pass for someone (decision 8).

**15. A holder's removal of their title sticks.** A title is given by a
patch's admins and shown beside the holder's name, there and on their
profile. The holder could remove it, and an admin could put it straight
back. So removing is also refusing the next one:

- `memberships.declines_title` (0 by default) is set when the holder
  sends `title: ""` on `PATCH /api/v1/users/me/memberships/{nodeId}`.
  It is set whether or not a title was there, because the handler never
  reads the title to decide anything; it is only set on a row that can
  hold a title at all (an active member or admin);
- while it stands, an admin's `title` on
  `PATCH /api/v1/nodes/{slug}/members/{userId}` is a 409 saying the
  member removed their title and only they can allow another. Clearing
  (`title: ""`) is never refused, since it can put nothing back;
- the holder turns it off with `allow_title: true` on their own
  membership, under My Patches where they removed the title. `false` is
  a 400: the way to refuse a title is to remove it. It only allows; the
  admins still have to give one;
- it ends with the membership, by a trigger with the same exception for
  an interim ban as the title's own (decision 3), so a person who leaves
  and comes back starts with nothing refused;
- the holder reads it as `title_declined` on `GET /api/v1/me/nodes` and
  on the PATCH's answer. The patch's own admins read it on the members
  list, where it replaces the control that would be refused. Nobody else
  is sent it;
- it travels in a seamrip with its row and is in the personal export. A
  seat's title is the chair's and is not affected.

The flag is the holder's wish and is read as one. The title itself is
still never read to decide anything, and `TestNoHandlerBranchesOnATitle`
still holds that. What this does not stop: an admin giving a title the
holder never removed, which the holder is told about and can remove
once, for good.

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
  is about the row's state and not about any one handler's intent. It
  reads `proposals` to tell an interim ban from a ban, and relies on a
  carried vote leaving `open` before the removal is written, which
  `resolveProposal` does and a test holds.
- A name pasted with invisible characters is stored without them, so the
  name read back can differ from the bytes sent.

## Not decided

- Whether an instance may turn the feature off.
- Whether a patch's admins may turn it off for their patch.
- A history of the names a member has used in a patch.
