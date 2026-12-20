# A release is news for admins and a page for everyone else

Date: 2026-12-09. Status: **adopted**; built. Sits beside
docs/adr/076-the-bulletin-is-the-one-broadcast.md and keeps it: nothing here
is a broadcast. Builds on docs/adr/085-only-a-person-can-call-a-release-breaking.md,
whose `release.json` it reads.

## Context

A `v*` tag publishes an image, a GitHub release and a `release.json`
(docs/adr/085), and then nothing happens. The image deploys nowhere by
itself. An instance admin learns a release exists by watching the repository
or by being told. On 2026-09-14 v0.26.0 published cleanly and the reference
instance stayed on v0.25.1 until somebody noticed.

Members learn about changes by finding them. v0.41.0 added mentions, a name
per patch, going to an event, pinned notices and a moderation log, and no
surface in the app says so.

The obvious fix is to announce each release to everyone, and it is the wrong
one for three reasons.

- **ADR 076.** The bulletin is the one broadcast Patchwork sends. Every
  other notification follows from a relationship the recipient already
  holds. A changelog sent to every account is a second broadcast, and
  CONTEXT.md lists "what's new for you" among the words the bulletin must
  not become.
- **The release notes are written for operators.** They say which
  migrations run and what a client must change. Most of a release is not
  news to a member, and what is news wants different words.
- **A fork is somebody else's quilt.** The notes are the project's. A
  seamripped instance's members hold no relationship with this repository,
  and its stewards may run a release behind, or patched.

Two audiences, then, and they need different things. An admin has to act on
a release. A member may want to know what changed, when they go looking.

## Decision

### The update notice

**1. An instance may check for a newer release, and it is off unless an
admin turns it on.** `update_check` in instance settings, default off. On,
the server fetches the latest release's `release.json` once a day through
`safehttp`. Patchwork makes no outside call at runtime that an operator did
not choose (CLAUDE.md, Key Principles), so this cannot be the default.

**2. The request says nothing about the instance.** A plain GET with a
generic user agent. It carries no domain, no version, no instance id and no
counts. The project keeps no list of who asked. The caller is added to
`aiPageOutbound`, so the AI page names it and
`TestEveryOutboundCallerIsOnTheAIPage` holds the claim.

**3. Where it looks is configuration.** `instance.release_source` in
`patchwork.yaml`, defaulting to this repository's releases. A fork points it
at its own releases or leaves the switch off. An instance never hears about
a release its own maintainers did not cut.

**4. The admin panel's Overview states it, and nothing else does.** "v0.41.0
is available. You run v0.40.0." with the release's summary line, its
`breaking` and `irreversible_migrations` flags in words, and a link to the
notes. `irreversible_migrations: true` reads "Take a backup first." It is
shown to instance admins only.

**5. One bell, to instance admins, and never an email.**
`admin.update_available`, `CategoryAdmin`, `AudienceSiteAdmins`, sent once
when a newer version is first seen. Admins hold the relationship that makes
this theirs, so ADR 076 is not touched. An admin who turned the check on
asked to be told, and Overview is a page most stewards rarely open. It is
normal priority for every release, `breaking` included: a breaking release
is riskier to take and no more urgent, so it does not earn the email that
high priority sends by default. A newer release replaces an unread bell
instead of adding a second, so an admin three releases behind has one.

**6. It never updates anything.** No pull, no restart, no button that does
either. docs/adr/085 put the judgement with a person and this keeps it
there.

**7. With the switch off, Overview still says what is running** and links
to the release source. A link an admin clicks is not a call the server
makes.

### The What's new page

**8. A quilt may keep a What's new page, written by its stewards.**
`/whats-new`, public. It is one Markdown document held in one instance
setting, the way the legal documents and the AI page's stewards' part are:
`GET /api/v1/whats-new`, and `PUT|DELETE /api/v1/admin/whats-new`. The
stewards write a dated heading for each entry and keep the newest on top by
hand. The project ships no text for it: what changed for this community, in
its own words, is the stewards' to say. It is edited in the admin panel
beside those other documents.

**9. Nobody is told.** No notification, no email, no badge, no dot on the
link and no "since you last visited". The page is read by whoever opens it.
This is the line that keeps it from being a second broadcast, and adding
any of those is a new decision and a new record.

**10. Empty is absent.** A quilt that has written nothing shows no footer
link and answers the page with a 404, the way a quilt that has listed no
native apps publishes neither well-known file.

**11. The page is signed by the quilt, never by a person.** No author name
or id is returned (docs/adr/023 keeps the admin roster unpublished). Writes
are audited as `admin.whats_new_set` and `admin.whats_new_clear`.

**12. The page says whether AI made it.** It carries one `ai_use` answer
for the whole document
(docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md), under the same
instance switch, saved with the text.

**13. It stays behind at the seamrip boundary and never federates.** A fork
runs its own version and writes its own page.

## Alternatives

- **Announce each release to every account.** Rejected for the three
  reasons in Context.
- **Post the release notes to the page automatically.** They are operator
  notes, and a fork would publish this project's words as its own.
- **A modal or banner on the first visit after an update.** A broadcast
  with a different delivery. It also fires for a release that changed
  nothing a member can see.
- **The update check on by default.** It is an outside call nobody chose,
  and it would make the AI page's outbound list say something a fresh
  install's operator never agreed to.
- **Send the running version with the check.** It would let the project
  count instances and versions. That is useful to the project and is not
  the operator's benefit, so it is left out.
- **Offer the release's summary line as a starting draft for an entry.**
  Deferred, not rejected. It needs the update check on, and it invites
  publishing a line written for operators.
- **Overview alone, with no bell.** A notice on a page an admin opens a few
  times a year is close to no notice, and the admin opted in to being told.
- **Email the admins about a breaking release.** `breaking` describes the
  work of updating, not a reason to hurry. If a release ever carries a
  security flag, emailing for that is a separate decision.
- **A table of entries.** It would give each entry its own date, address
  and `ai_use` answer. It would also need a migration, a seamrip decision,
  and a place in account deletion and the personal export, for a page a
  steward edits perhaps monthly. One document costs none of that and
  matches how the other steward-written pages already work.

## Consequences

- One new outbound caller, opt-in, listed on the AI page.
- Two instance settings (the switch and the page's text) and one
  `patchwork.yaml` key, all optional. None makes a release `breaking`.
- No new table and no migration. One admin editor, one public page and a
  footer link that appears only when there is something to read.
- One notification type, for instance admins only, never emailed by
  default.
- An entry has no address of its own. A steward who wants to link to one
  links to the page.
- `GET /api/v1/instance` gains nothing about updates: the available version
  is the admin panel's and is not public.

## As built

Four things the decisions above did not say, settled while building.

- **The switch is on Overview, in the Version section it controls.** Turning
  it on asks the release source on that request, so the page answers at
  once; turning it off forgets what the last check found.
- **A build with no version of its own is never told a release is newer.**
  A development build reports `dev`, and nothing can compare that.
- **The links to releases and notes exist only for a GitHub repository's
  releases**, the one source whose pages have a known shape. Any other
  `release_source` is fetched the same way and shown with no link, since a
  guessed address would be worse than none.
- **`GET /api/v1/instance` gains `whats_new`**, a boolean, so the footer
  knows whether to link the page without asking for it.

The properties are held by tests in
`internal/handler/a_release_is_news_for_admins_test.go`: nothing is fetched
with the switch off, the request carries two fixed headers and no query, a
release rings once, an unread bell is replaced, and writing the page rings
nobody.
