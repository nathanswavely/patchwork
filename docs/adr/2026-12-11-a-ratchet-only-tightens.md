# A ratchet only tightens

Date: 2026-12-11. Status: **accepted**; implemented. Applies
docs/adr/2026-09-16-a-name-nobody-has-to-ask-for.md's reasoning to
baselines: a rule that depends on everybody remembering it decays, so the
build holds it.

## Context

An outside review of the repository (2026-12-10) found that
`errcheck.baseline`, the list that lets CI gate new discarded errors
without waiting on the old ones, had grown from 1,789 entries on
2026-09-19 to 1,873. Twenty-four commits had added lines to it. None of
them was dishonest. The check's own failure message printed the command
that regenerates the baseline, the Makefile said an addition was fine if
"you meant to add" it, and a session told to make CI pass did what both
said. Among the additions were writes on the election path: seating a
winner, and clearing a voter's earlier ballot.

The check compared the tree with the list, so editing the list satisfied
it. Any baseline checked that way turns both ways.

More than half the file was not risk at all: 912 entries were in test
files and about 140 were `defer rows.Close()` or `defer tx.Rollback()`.
A list that long is not read, and a list nobody reads is easy to add to.

The same review asked for a limit on file size, because the largest files
(`QuiltCanvas.svelte` at 3,495 lines, `proposals.go` at 2,377) only grow.
That is the same shape of rule and would have failed the same way.

## Decision

1. **A baseline is compared with main's copy, not only with the tree.**
   `scripts/ratchet-check.sh` runs on every pull request and fails if
   `errcheck.baseline` has a line main's does not, or if
   `filesize.ceilings` has an entry or a higher number main's does not.
   A pull request cannot edit main's copy. Removing lines and lowering
   numbers always passes.

2. **Entries match on the text of the line**, as before. So editing a line
   that discards an error counts as a new discard, and the error is
   handled in the same change. Touch it, fix it.

3. **The errcheck baseline counts only what is worth reading.** Test files
   are not checked (`-ignoretests`), and `Close` on a query's rows and
   `Rollback` on a transaction are excluded by signature
   (`scripts/errcheck-exclude.txt`). That took the file from 1,873 entries
   to 697 with no change to any Go source.

4. **No source file over 800 lines is added, and none already over it
   grows.** `TestNoSourceFileOutgrowsItsCeiling` holds the tree to
   `filesize.ceilings`; the ratchet check holds the list to main. A
   ceiling above its file is slack and not a failure, because failing on
   it would make two branches that trim the same file conflict on one line
   of the list. `make filesize-ceilings` takes the slack up.

5. **There is no way past the check from inside a pull request.** The
   instruction for a person or an agent is to fix the code or stop and ask
   the maintainer. A sanctioned exception, when one is built, will be the
   maintainer's sign-off on sensitive paths, which nothing in a branch can
   produce.

## Consequences

- A fix to a large file that adds lines has to move at least as many out.
  That is the cost of the rule and it falls on ordinary work. If it proves
  too tight, the limit is what changes, in a change that says so.
- The first pull request to carry this rewrites `errcheck.baseline`
  wholesale, so a branch in flight that had added a line to the old file
  conflicts there. The resolution is main's copy and a handled error.
- Excluding `(*sql.Rows).Close` and `(*sql.Tx).Rollback` by signature also
  excludes the few calls that are not deferred. A failed query is reported
  by `rows.Err()` and a failed transaction by `Commit`, which errcheck
  still checks.
- `slopchop` moved into `web/package-lock.json` in the same change. It was
  fetched by `npx --yes` at an exact version no lockfile recorded, so
  `npm audit` and the signature check never saw it.
- The 697 remaining entries are a backlog to burn down, starting with the
  election writes that prompted this.
