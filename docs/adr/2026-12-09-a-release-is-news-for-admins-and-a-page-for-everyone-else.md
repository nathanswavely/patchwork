# A release is news for admins and a page for everyone else

Date: 2026-12-09. Status: **proposed**; not built. Sits beside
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

**5. One bell per release, to instance admins.** `admin.update_available`,
`CategoryAdmin`, `AudienceSiteAdmins`, normal priority, sent once when a
newer version is first seen. Admins hold the relationship that makes this
theirs, so ADR 076 is not touched. A release that is `breaking` is high
priority, so it can be emailed.

**6. It never updates anything.** No pull, no restart, no button that does
either. docs/adr/085 put the judgement with a person and this keeps it
there.

**7. With the switch off, Overview still says what is running** and links
to the release source. A link an admin clicks is not a call the server
makes.

### The What's new page

**8. A quilt may keep a What's new page, written by its stewards.**
`/whats-new`, public. Entries are a title, a Markdown body and a date,
newest first. The project ships no text for it: what changed for this
community, in its own words, is the stewards' to say. It is edited in the
admin panel beside the legal documents and the AI page's stewards' part.

**9. Nobody is told.** No notification, no email, no badge, no dot on the
link and no "since you last visited". The page is read by whoever opens it.
This is the line that keeps it from being a second broadcast, and adding
any of those is a new decision and a new record.

**10. Empty is absent.** A quilt with no entries shows no footer link and
answers the page with a 404, the way a quilt that has listed no native apps
publishes neither well-known file.

**11. An entry is signed by the quilt, never by a person.** No author name
or id is returned (docs/adr/023 keeps the admin roster unpublished). Writes
are audited as `admin.whats_new_create`, `_update` and `_delete`.

**12. An entry says whether AI made it.** It carries `ai_use` like every
other post (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md), under
the same instance switch.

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

## Consequences

- One new outbound caller, opt-in, listed on the AI page.
- One instance setting and one `patchwork.yaml` key, both optional. Neither
  makes a release `breaking`.
- One new table for entries, one admin editor, one public page and a footer
  link that appears only when there is something to read.
- One notification type, for instance admins only.
- `GET /api/v1/instance` gains nothing about updates: the available version
  is the admin panel's and is not public.

## Open questions

- Whether decision 5's bell is wanted, or Overview alone is enough.
- Whether entries (decision 8) are worth a table, or one Markdown document
  the stewards keep in order by hand would do.
