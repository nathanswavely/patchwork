# Contributing to Patchwork

If you see any issues or have any ideas, please reach out! I'm building Patchwork as a labor of love, and there are many things that I may have missed. There may also be security concerns that I in my front-end focused experienced missed. Please feel free to PR, big or small.

## Dev setup

Requirements: Go 1.25+, Node 20+.

```sh
cp patchwork.yaml.example patchwork.yaml   # edit name, domain, geography
cd web && npm ci && cd ..
make dev        # Go backend + Vite dev server with hot reload
make seed       # optional demo data (fictional; see docs/adr/009)
```

Every workflow here goes through `make`, and Windows ships none. If you have
MinGW-w64 — WinLibs installs it, and you likely already do, since cgo needs
gcc — you already have make under another name: `mingw32-make.exe`. Put a
`make.cmd` on your PATH and the documented commands work verbatim:

```bat
@echo off
mingw32-make.exe %*
```

WSL is the other route if you'd rather; the smoke test already runs that way.

`make build` writes the server binary to `./patchwork`. Set `PATCHWORK_BIN`
to an absolute path to send it somewhere else. This is useful on Windows, where
the firewall keys its rule to the executable's full path, so a per-worktree
binary prompts as a new program every time. Pointing every worktree at one
path means approving once. The tradeoff: worktrees then share a binary and
can't run servers simultaneously.

Before opening a PR:

```sh
make test       # go test + vitest
make test-e2e   # Playwright suite (seeds its own test DB)
```

CI runs the same suites plus `go vet`, `govulncheck`, and npm audit.

## Finding your way around

- CONTEXT.md: the vocabulary glossary. Backend code uses generic terms
  (node, event, proposal); the UI speaks "textile" (patch, quilt, charter,
  thread). Code, database columns, and API endpoints always use the
  backend terms; only UI copy translates.
- docs/adr/: design decisions, indexed by status in
  [docs/adr/README.md](docs/adr/README.md). If a change contradicts an
  accepted ADR, the PR should either follow the ADR or include a new one.
- CLAUDE.md: orientation for coding agents. If you work with one, point
  it there; if you don't, you can ignore it.

## Conventions

- Go stdlib router, no frameworks. SQLite with the PRAGMAs listed in
  CLAUDE.md. Cursor pagination on all list endpoints. UUIDv7 IDs,
  ISO 8601 TEXT timestamps.
- Behavior changes come with tests. The e2e suite is the backbone.
  Regression tests reference the issue or ADR that motivated them.
- The binary must stay comfortable on a Raspberry Pi 4 with 2GB RAM; be
  suspicious of dependencies.

## Naming an ADR or a migration

Take today's date and write a sentence. There is nothing to look up and
nobody to ask:

```
docs/adr/2026-09-16-a-name-nobody-has-to-ask-for.md
migrations/20260916T143207_suggested_tags.sql
```

ADRs use `YYYY-MM-DD-slug.md`. Migrations use `YYYYMMDDTHHMMSS_slug.sql`,
with seconds, because for a migration the timestamp decides what runs
first.

Both number spaces are closed: ADRs stopped at 115 and migrations at 074,
and no new record is ever numbered. Those files keep their names and every
citation to them keeps working. A retired ADR keeps its number and gains a
status line; `migrations/006` is intentionally absent.

Why, and why nothing was renamed, is
[docs/adr/2026-09-16-a-name-nobody-has-to-ask-for.md](docs/adr/2026-09-16-a-name-nobody-has-to-ask-for.md).
Short version: a sequential number is claimed from a counter whose real
state is the union of every branch in flight, which no branch can see, so
two branches pick the same one and both are right.

## AI-assisted contributions

Acceptable. Much of Patchwork is built via AI coding. Two rules: disclose it
(keep the `Co-Authored-By` trailer your tool adds), and review what you
submit. You are the author of your PR; "the model wrote it" is not a
review process.

## Proposing an AI feature

Patchwork doesn't use AI to evaluate, train on, or compile any user
behavior or attributes. There may be AI tools that promise to help with
things like moderation or aggregation, and extra caution is applied there
because society has not effectively negotiated equitable use of the
technology. If you truly believe a particular AI tool aligns with the
mission, you are free to suggest it. Be warned that you will need to make a
case that goes beyond convenience and considers the ethical and
community-impact externalities.

## Security issues

Never through the public tracker. See [SECURITY.md](SECURITY.md).
