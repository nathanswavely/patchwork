# A person reads what decides who may do what

Date: 2026-12-11. Status: **accepted**; implemented, pending two
repository settings only the owner can make (below). Sits beside
docs/adr/2026-12-11-a-ratchet-only-tightens.md, which names this as the
sanctioned exception it did not build.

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

1. **A list of Tier 1 paths, in the repository.** `.github/tier1-paths`:
   `internal/auth`, `internal/middleware`, `internal/ap`,
   `internal/safehttp`, `internal/attest`, `internal/seamrip`,
   `internal/database`, `migrations/`, the route table, the handler files
   that hold the gate helpers and the election and removal mechanics, the
   test files that hold the guard allowlists, and CI, scripts and the
   baselines. The allowlists are there on purpose: they are where a
   failing guard test is made to pass.

2. **A check the maintainer approves.** `.github/workflows/sign-off.yaml`
   lists the files a pull request changes. If none is Tier 1 the
   `sign-off` check passes at once. If any is, a job waits on the
   `human-review` environment, whose required reviewer is the maintainer,
   and `sign-off` passes only when that job was approved. An environment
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

Considered and not chosen: a second account for agents to open pull
requests from, with CODEOWNERS (closest to the review's remedy, but it
changes how every session works and needs an account to run); and a
sign-off ledger file in the repository (an agent can write the file, so
it records intent and enforces nothing).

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
  carefully. The list is short so that reading carefully is possible.
- Whether the agents' own GitHub access could approve a pending
  environment review has not been tested, because trying it would be the
  thing the gate forbids. If it can, the remedy is in that access's
  permissions, not in this workflow.
- A pull request opened before this workflow reached main gets no
  `sign-off` run until its next push.
- The handler files on the list are named by glob. A new file that holds
  a gate is Tier 1 only once someone adds it, so the list needs the same
  care as `openToAnyone`.
