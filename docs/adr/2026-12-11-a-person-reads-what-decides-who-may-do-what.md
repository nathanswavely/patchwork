# A person reads what decides who may do what

Date: 2026-12-11. Status: **accepted**; implemented, pending two
repository settings only the owner can make (below). Sits beside
docs/adr/2026-12-11-a-ratchet-only-tightens.md, which names this as the
sanctioned exception it did not build. **Amended the same day** (the
list was cut and the reviewer guide added; see "Amended" below).

## Context

An outside review (2026-12-10) could not see pull request reviews and
guessed from commit history that agents were reviewing agents' work. The
repository's settings confirm it. The `main` ruleset requires a pull
request and zero approvals, code-owner review is off, there is no
CODEOWNERS file, and the pull requests sampled had no reviews at all.
About 58% of commits carry an agent trailer, and feature branches were
being merged into each other before reaching main, so what a person had
actually read was not recoverable from the record.

The copy ledger already draws this line for words: every string a visitor
reads carries who wrote it, and a person signs off. Nothing drew it for
the code that decides who may sign in, read a room, cast a ballot, or
change the schema.

The review's remedy was CODEOWNERS with a required code-owner approval.
That cannot work here. Every pull request is opened under the
maintainer's own account, because the agents act through it, and GitHub
does not let an author approve their own pull request.

## Decision

1. **A short list of Tier 1 paths, in the repository.**
   `.github/tier1-paths`: `internal/auth`, `internal/middleware`,
   `internal/attest`, `internal/ap`, `internal/safehttp`,
   `internal/database`, `migrations/`, the handler files that hold the
   gate helpers and the election and removal mechanics, the two test
   files that hold the route guard's allowlists and fixtures, the
   workflows, and the gate's own three files. The allowlists are there on
   purpose: they are where a failing guard test is made to pass. A path
   is on the list only if a change to it can move who may sign in, who
   may read or decide, what crosses to another machine, or what the
   schema is.

2. **A check the maintainer approves.** `.github/workflows/sign-off.yaml`
   lists the files a pull request changes. If none is Tier 1 the
   `sign-off` check passes at once. If any is, a job waits on the
   `human-review` environment, whose required reviewer is the maintainer,
   and `sign-off` passes only when that job was approved. The maintainer
   is asked only once the description carries a reviewer guide (7). An environment
   approval is the one human signal GitHub offers that the author of a
   pull request can give and that a commit cannot.

3. **The gate is read from main.** The workflow runs on
   `pull_request_target`, and fetches the path list and the matcher from
   the base branch. A pull request that edits the workflow, the list or
   the matcher changes nothing about its own check. It never checks out
   the pull request's code.

4. **Every push asks again.** An approval belongs to one run, so it covers
   the diff that was read.

5. **It fails closed.** GitHub creates an environment the first time a
   job names it, unprotected, and such a job passes without anyone. The
   workflow checks that `human-review` has a required reviewer and fails
   `sign-off` if it does not, or if it cannot tell.

6. **A pull request targets main.** No stacking on another open pull
   request's branch and no merging feature branches into each other,
   unless the maintainer asked for it.

7. **A Tier 1 pull request says what to read.** Its description carries
   a `## Reviewer guide` with three answers: what the change does to who
   can do what, which ADR or CLAUDE.md rule it changes, narrows or
   reverses, and the files and lines to open. `scripts/reviewer-guide-check.sh`,
   read from main like the matcher, fails the `tier1-paths` job when the
   section or an answer is missing or when no file and line is named, and
   the approval is not requested until it passes. The guide is printed on
   the run's summary page, beside the list of Tier 1 files, which is the
   page the approval is given from. It fails rather than warns: a warning
   is one more thing on a page nobody reads, and a missing guide costs
   the author one edit and one re-run.

Considered and not chosen: a second account for agents to open pull
requests from, with CODEOWNERS (closest to the review's remedy, but it
changes how every session works and needs an account to run); and a
sign-off ledger file in the repository (an agent can write the file, so
it records intent and enforces nothing).

## Amended (2026-12-11, the day it merged)

The first pull request the check held made the problem plain to the
maintainer: asked on most pull requests, with nothing to say what
mattered in the diff, the approval would become a click. Two changes.

**The list was cut.** Over the two weeks before, the first list would
have asked on 33 of 85 merges. Taken off:

- `cmd/patchwork/routes.go`. Every new endpoint edits it, and
  `TestEveryMutatingRouteRefusesAStranger` already walks the table. What
  stays is the file that test's allowlists and fixtures live in, which is
  where a route is excused from it.
- `internal/seamrip/`. Its two guard tests fail the build on a table with
  no decision, and nearly every change there arrives with a migration,
  which asks anyway.
- `errcheck.baseline` and `filesize.ceilings`. The ratchet check compares
  them with main's copy, and a tightening is not worth a read.
- `scripts/` apart from the gate's own two, `.github/dependabot.yml`,
  the Dockerfile, the Compose file and the Caddy files.
- The handler files for account deletion, tombstones and mentions. They
  are about privacy and they have guard tests, but they do not decide who
  may do what.

Kept although it was proposed to drop CI as a whole: `.github/workflows/`.
A pull request runs its own copy of `ci.yaml`, so it is the one place a
branch can switch off the ratchet check, a test job or a scanner for
itself, and it changed in three of those 85 merges.

The cut is modest, 33 to 27, because migrations are most of the traffic:
19 of the 85 merges added one, and all 25 files were additions. They stay
on the list. A migration cannot be edited once it has merged, and a
column's default can decide who reads something. If the count proves too
high, the next cut is to ask only when an existing migration is edited,
renamed or removed.

**The reviewer guide was added** (decision 7). The same day a security
fix from another reviewer required step-up to add or remove a passkey,
which reverses docs/adr/017 for a person who has lost their only one, and
nothing in its description said so. That is the line the guide's second
answer exists for. The guide is written by the author of the change, so
it can be wrong or incomplete. It is a claim with line numbers beside it,
which is something a reader can check in a minute, where "please review"
was not.

## What the owner sets, once

- Settings, Environments: create `human-review`, add yourself as a
  required reviewer, leave "Prevent self-review" off.
- Settings, Rules, Rulesets, `main`: add `sign-off` (and `copy`) to the
  required status checks. Add `sign-off` only after it has passed on one
  pull request, since a required check that cannot run blocks everything.
- The ruleset lets the admin role bypass it. The check only means
  something while that bypass goes unused for Tier 1 changes.

## Consequences

- A Tier 1 pull request waits for a person. That is the point, and it is
  also a queue of one. Keeping Tier 1 changes small and separate from
  feature work is what keeps the queue short.
- The approval says a person approved the run. It cannot say they read
  carefully. The list is short and the guide names the lines so that
  reading carefully is possible.
- Whether the agents' own GitHub access could approve a pending
  environment review has not been tested, because trying it would be the
  thing the gate forbids. If it can, the remedy is in that access's
  permissions, not in this workflow.
- A pull request opened before this workflow reached main gets no
  `sign-off` run until its next push.
- A pull request that turns a check off in a file that left the list
  (a script the workflows call, say) is not held. The ratchet baselines
  are still compared with main's, and the workflows that call the scripts
  are still read.
- The description is edited without a push, so a guide can change after
  the approval. The approval is for the diff of that run; the guide is
  how the reader found their way through it.
- The handler files on the list are named by glob. A new file that holds
  a gate is Tier 1 only once someone adds it, so the list needs the same
  care as `openToAnyone`.
