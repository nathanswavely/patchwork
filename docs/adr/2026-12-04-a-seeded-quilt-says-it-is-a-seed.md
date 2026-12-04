# A seeded quilt says it is a seed, and its published keys are asked for

Date: 2026-12-04. Status: accepted. Amends docs/adr/009 and docs/adr/010.

## Context

docs/adr/009 gives the seed two purposes, the dev/E2E fixture and the
evaluation demo, and names a hosted showcase as "a future *complement*".
Quilthost is now standing one up: the seed, served on the unmodified
binary, that nobody can sign in to. Three things in this repository were in
its way (#500, #501, #502).

- **The seeder always wrote six sessions with fixed tokens**
  (`dev-admin-token` and the rest). docs/adr/010 put them in the README so
  an evaluator could sit in every chair. On any seeded instance a stranger
  can reach, instance admin cost one cookie, and there was no way to seed
  without them. Quilthost worked around it by deleting every `sessions` row
  before first start, a second program reaching into a table whose shape
  belongs here.
- **Nothing inside a seeded instance said it was fiction.** Only the README
  did. A screenshot, a shared link or a hosted copy carried the fiction
  without the disclaimer.
- **The glossary read as forbidding the showcase.** CONTEXT.md's Seed entry
  said the seed "must not bootstrap a real instance" and listed "demo
  instance" under _Avoid_, so a reader meeting it before ADR 009 concluded a
  hosted copy was ruled out.

## Decision

**Dev sessions are opt-in.** `cmd/seed` writes them only under
`-dev-sessions`. `make seed`, `make seed-force` and the e2e global setup
pass it, so every local workflow and both e2e harnesses behave as before;
a bare `go run ./cmd/seed/` (what a hosted example quilt runs) writes no
session at all, and its summary says how to ask for them. The safer
default costs three call sites; the other way round, a flag to *skip* them,
leaves the unsafe state as what you get by not knowing. The README now says
the tokens are public and the instance belongs on your own machine.
`TestDevSessionCallersAskForThem` holds the three callers, because a caller
that stopped asking would fail as a quiet 401 rather than as anything that
names the flag.

**The seed writes its own Label** (docs/adr/023): published, saying the data
is Patchwork's seed fixture, that every person and organization is invented
and only the geography is real, with a link to the source. The text lives
in `cmd/seed/label.go`, which `.slopchop.json` now reads as copy.

A Label cannot publish without a listed steward, and the issue left open
whether the seed should list one from its cast or state that a fixture has
none. It lists one: the seed's instance admin, `patchwork-admin`, whose
blurb says it is a seed account and not a real person, and the prose says
the steward is invented too. Bending the floor of one for the seed would
need a branch in the Label's publish rule that real quilts could then reach,
and a published Label is the only one a visitor reads. Being honest is the
prose's job, which it does in its first lines.

**The glossary separates the dataset from the hosted thing.** The Seed
entry now says what the rule protects: the seed never becomes the starting
content of a real community. Serving the seed and nothing else is allowed,
and that is an **example quilt**, a new entry. Two things make an instance
one: no real users, and it says it is fiction. "Example quilt" is
Quilthost's working term, adopted rather than ADR 009's "showcase" so one
word serves both repositories; "demo" and "sandbox" stay avoided because
both promise something a visitor can try. "Demo instance" stays under
_Avoid_ as a name for the seed itself.

## Consequences

- Anyone with an existing seeded database keeps its sessions until they
  re-seed; `make seed-force` writes them again.
- The seeded Label is published, so a seeded quilt shows the attribution
  strip's steward, the onboarding Label panel, and accepts Label messages
  (docs/adr/2026-12-02-the-label-takes-a-message.md), where an unseeded
  one stays blank. A hosted example quilt therefore has a message form that
  rings an invented admin who never reads it; that is Quilthost's to weigh.
- `-force` now also clears the Label tables before re-seeding.
