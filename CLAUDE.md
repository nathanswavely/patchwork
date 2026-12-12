# Patchwork

Open source, self-hostable community organizing platform. Go + SQLite + Svelte. "Be the Pattern."

## What This Is

Patchwork is a platform for grassroots communities to organize, govern, and discover each other. The reference implementation is for the Lancaster, PA arts scene, but it's white-label from day one — any community can seamrip (fork) and deploy their own.

## Tech Stack

- **Backend:** Go (net/http stdlib router), single binary
- **Database:** SQLite with WAL mode (see PRAGMA config below)
- **Frontend:** Svelte SPA, compiled to static assets, embedded in Go binary via embed.FS
- **Reverse proxy:** Caddy (auto-HTTPS via Let's Encrypt)
- **Deployment:** Docker Compose (single container + Caddy)
- **Auth:** Magic links (SMTP, optional) + invite links (no SMTP) + WebAuthn/passkeys (go-webauthn/webauthn)
- **Short links:** an optional second domain that redirects `short.example/{slug}` to the patch (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md); QR codes drawn in the browser by `qrcode-generator`
- **Maps:** Leaflet, with MapLibre GL drawing OpenFreeMap vector tiles (no API key — docs/adr/077, `web/src/lib/basemap.js`)
- **Address suggestions:** an optional local **gazetteer** — an OpenStreetMap extract cropped to the instance radius, built offline by `cmd/gazetteer` and copied in as a SQLite file (docs/adr/082). No geocoding service, no key, nothing fetched at runtime. It only ever *proposes* a marker; a coordinate is saved when a person confirms it, so an instance without the file behaves exactly as before
- **Visualization:** D3.js treemap (quilt view — the signature visual)
- **Design system:** Liquid Textile, vendored in `web/src/vendor/liquid-textile/` (docs/adr/2026-10-11). Never edit those files: change Liquid Textile and run `scripts/sync-lt.sh`. Patchwork's `--color-*` and spacing tokens are aliases of its `--lt-*` ones. The shared classes are Liquid Textile's: `lt-btn` (`-primary`, `-secondary`, `-danger`, `-ghost`, `-link`, `-sm`), `lt-card`, `lt-section`, `lt-table-wrap` + `lt-table`, `lt-muted`, `lt-error-text`, `lt-success-text`, `lt-fade-in`, `lt-scroll-thin`; there is no `.btn` or `.card` any more (`.badge` is still Patchwork's until it moves to `lt-pill`/`lt-tag`)

## Project Structure

```
patchwork/
├── cmd/
│   ├── patchwork/          # main.go entry point
│   ├── gazetteer/          # local place index builder (seamrip-free, offline)
│   ├── seed/               # seed data generator
│   ├── export/             # data export CLI (seamrip)
│   └── import/             # data import CLI (seamrip)
├── internal/
│   ├── config/             # patchwork.yaml loading
│   ├── database/           # SQLite connection, migrations, PRAGMA init
│   ├── auth/               # magic links, invite links, WebAuthn, sessions
│   ├── handler/            # HTTP handlers (nodes, events, proposals, admin, tree,
│   │                       #   governance hub, claims/unclaimed, notifications, AP inbox,
│   │                       #   user profiles, noticeboard + its patch report queue)
│   ├── middleware/          # auth, rate limiting, CSRF, CORS, logging
│   ├── model/              # Go structs for all entities
│   ├── ap/                 # ActivityPub: actors, HTTP signatures, keypairs, delivery worker
│   ├── eventsource/        # event sources: ICS fetch/parse/expand, sync reconciler, worker (docs/adr/031);
│   │                       #   repeating events' rule expansion and hourly top-up (series.go)
│   ├── gazetteer/          # optional local place index — reader + builder (docs/adr/082)
│   ├── safehttp/           # SSRF-guarded HTTP client shared by ap and eventsource
│   ├── governance/         # git-backed charter repos, templates, rules, defaults,
│   │                       #   repo repair from the canonical rows (docs/adr/084)
│   ├── notifications/      # notification channels, email, reminder worker
│   ├── weblink/            # the SPA paths Go emits (notification/email/feed links)
│   └── seamrip/            # export/import portability boundary (docs/adr/002)
├── migrations/             # SQL migration files (timestamped; 001-075 legacy numbered, 006 absent)
├── docs/                   # DEPLOYMENT.md, adr/ (decision records; adr/README.md is the index)
├── web/                    # Svelte project (npm, builds to web/dist/)
├── CONTEXT.md              # canonical vocabulary glossary (backend vs UI terms)
├── docker-compose.yaml
├── Dockerfile
├── Caddyfile
├── Makefile
├── patchwork.yaml.example  # example config
└── CLAUDE.md
```

### Naming a record (ADRs and migrations)

**Take today's date and write a sentence. There is nothing to look up and
nobody to ask.**

```
docs/adr/2026-09-16-a-name-nobody-has-to-ask-for.md
migrations/20260916T143207_suggested_tags.sql
```

ADRs use `YYYY-MM-DD-slug.md`; migrations use `YYYYMMDDTHHMMSS_slug.sql`,
with seconds because for a migration the timestamp is the *run order* and
two on the same day need a determinate one. For an ADR the date is only a
label, and two on the same day are told apart by their sentences.

`date +%Y-%m-%d` and `date -u +%Y%m%dT%H%M%S` produce them.

**Both number spaces are closed.** ADRs stopped at 117 and migrations at
075 (the cutover ADR said 115 and 074; two branches in flight landed after
it, and a merged migration is never renamed, so the line moved rather than
the files). Those files keep their names forever, every `docs/adr/0NN`
citation keeps resolving, and no new record is ever numbered.
`TestNewRecordsAreNotNumbered` fails the build on a new `NNN-` or `NNN_`,
because the realistic way this decays is mimicry: 117 numbered files are a
strong pattern to copy. `migrations/006` is still intentionally absent and
a retired ADR still keeps its number and its status line.

Why this replaced sequential numbering is
`docs/adr/2026-09-16-a-name-nobody-has-to-ask-for.md`. The short version:
a number was claimed from a counter whose real state is the union of every
branch in flight, which no branch can see. Two worktrees read "the highest
number on disk", picked the same next one, and were both right locally.
The ritual that guarded it (check `origin/main`, then open PRs, then local
branches, then re-check before merge) asked a question whose answer
expired, and its cost grew with exactly the parallelism this project runs
on. Two ADR 017s and two migration 066s reached main anyway.

**Never rename a migration that has merged.** The runner records the whole
filename in `schema_migrations` and migrations are not idempotent
(`CREATE TABLE`, `ALTER TABLE ... ADD COLUMN`), so a renamed file looks
pending, re-runs, errors, and `database.Open`'s error is `log.Fatalf`. A
bare `git mv` is a fleet that will not boot. The only safe rename pairs
with an entry in `renamedMigrations` (`internal/database/database.go`),
which rewrites the recorded row in place, and it must be tested from a
database carrying the *old* name, never from a fresh migrate, which is the
one database that cannot show the problem. Those entries are permanent.
Timestamped names exist so you never need this.

**A citation is a path now.** Cite a new ADR by its filename
(`docs/adr/2026-09-16-a-name-nobody-has-to-ask-for.md`), which resolves,
rather than by a bare number, which never did. Legacy ADRs keep being
cited as `docs/adr/0NN`.

### When a clean merge is not a working merge

The naming collision is gone. Two others are not, and git is equally blind
to both.

**The code form.** Two branches each added a `jsonString` helper — one in
`internal/handler/programs.go`, one in `internal/handler/event_sources.go`
— so the merge was clean and the package stopped compiling. A green PR
does not stay green just because main merged without conflicts: **build
and run the suites after merging main**, before treating a quiet merge as
a working one. Shared helper names, new columns on a table two branches
both touched, and a route registered twice all fail this way.

**The ledger form, which announces itself by going quiet.**
`copy/ledger.json` is generated: `make copy-sync` (SlopChop) rewrites the recorded
line number of every string in any file a branch touched. So two branches
that share no source file at all still conflict there, and the more
parallel work is in flight the more certain it is. What makes it worth its
own paragraph is the symptom. A conflicted PR has no mergeable ref for
GitHub to build, so **no workflow starts at all** — and `gh pr checks`
answers `no checks reported`, which reads like a clean board rather than a
blocked one. PR #253 sat that way twice, the second time 30 commits behind
main. **When checks do not appear within a minute or two, check
`gh pr view <n> --json mergeable` before assuming anything is passing.**

Resolve it by regenerating, never by hand: take main's copy whole
(`git checkout --theirs copy/ledger.json`), then re-run
`make copy-sync`, which rebuilds the line numbers from
the merged source. Then confirm you clobbered nobody's decision —

```sh
git diff --cached origin/main -- copy/ledger.json | grep -cE '^[-+] *"status"'
```

should print `0`, since a correct resolution moves line numbers and nothing
else. Hand-merging the hunks is how a reviewed string quietly reverts to
`unreviewed`, and the ledger exists precisely to keep that record honest.

### A ratchet only tightens

**Never add a line to `errcheck.baseline`, and never add an entry to
`filesize.ceilings` or raise a number in it. Fix the code, or stop and
ask.** Both files grandfather a backlog, and both are compared with
main's copy on every pull request (`scripts/ratchet-check.sh`, `make
ratchet`), so an addition fails CI whatever the tree looks like
(docs/adr/2026-12-11-a-ratchet-only-tightens.md). The errcheck baseline
grew by 84 entries in twelve weeks before that check existed, each one
added by a session doing what the failure message told it to.

- **errcheck**: an entry matches on the text of its line, so editing a
  line that discards an error means handling that error in the same
  change. After fixing discards, `make errcheck-baseline` removes their
  lines. Test files and `rows.Close()` / `tx.Rollback()` are not counted
  (`scripts/errcheck-exclude.txt`).
- **file size**: no new source file over 800 lines, and a file already
  over it does not grow (`TestNoSourceFileOutgrowsItsCeiling`). Adding to
  one means moving at least as much out into a file of its own. After a
  split, `make filesize-ceilings` lowers the numbers.
- **citations**: `TestEveryADRCitationResolves` fails on a `docs/adr/...`
  citation that names no record. Wrapping a dated filename across lines is
  fine; a range (`083-085`) is not, so cite each record.

### Where a person reads the diff

`.github/tier1-paths` lists the paths where a person, not a test and not
another session, reads the change before it merges: auth, middleware,
federation, migrations, the helpers that decide who may read or decide,
the route guard's allowlists, and the workflows
(docs/adr/2026-12-11-a-person-reads-what-decides-who-may-do-what.md). A
pull request that touches one waits on the `sign-off` check until the
maintainer approves it in GitHub, and every push asks again. The list is
kept short so that the read stays a read.

- **You cannot pass it and must not try.** The workflow and the list are
  read from main, so editing either in a branch changes nothing for that
  branch.
- **Write the reviewer guide, or nobody is asked.** A pull request that
  touches a Tier 1 path carries this in its description, and the
  `tier1-paths` job fails until it does (`scripts/reviewer-guide-check.sh`
  holds the format). After adding it to an open pull request, re-run the
  failed job; editing a description starts no run.

  ```
  ## Reviewer guide

  **Who can do what:** what a caller can now do, read or decide that they
  could not before, or no longer can. "Nothing changes" is a claim the
  reader will check.

  **Decisions touched:** each ADR or rule in this file that the change
  alters, narrows or reverses, by path. Say "reverses" when it does.
  "None" is an answer.

  **Read these lines:** internal/auth/session.go:120-164, and why those.
  ```

  The second answer is the one that matters most. A security fix once
  required step-up to add or remove a passkey, reversing docs/adr/017
  inside a pull request about something else, and its description did not
  mention it. Read the ADRs the files cite before answering, and keep the
  Tier 1 part of the diff small: it is going to be read line by line.
- **Keep Tier 1 changes out of unrelated work.** A feature that needs one
  migration and forty other files is easier to sign off as two pull
  requests than as one.
- **A pull request targets `main`.** Do not open one against another open
  pull request's branch, and do not merge one feature branch into
  another, unless the maintainer asked for the stack. What a person
  approved has to be what merges.
- **A new gate helper or guard allowlist joins the list** in the pull
  request that adds it.

### Verifying frontend changes

There is no Svelte render library in this project — every frontend test asserts against **source text**, so the suite cannot catch a rendering bug. Run the app and read the page for anything user-visible. In one session four of five browser checks found real defects the green suite had missed, including a page reciting a voting mechanic its patch does not run.

Every development run binds loopback: `make run`, `make dev` and both e2e
harnesses set `PATCHWORK_HOST=127.0.0.1`, and a hand-written `patchwork.yaml`
should carry `server.host: "127.0.0.1"`. Windows Firewall prompts for each
new executable path that listens on all interfaces, which a worktree build or
a `go run` is every time, and never for a loopback listen.

Two gotchas that recurred: Svelte trims whitespace at the head of an `{#if}` body, so `{formatDay(d)}{#if x} · more{/if}` renders as "2026· more" — use `{' · '}` as an expression. And an endpoint whose payload a form spreads back into a submission must send **every** field, or the ones it drops get silently reset.

## Data Model

### Core Principle: Flat Patches, Inferred Connections

All communities are **patches** — flat, equal entities. A band and a venue are both patches. There is no hierarchy (no parent/child nodes). Connections between patches are **inferred from shared members**, not manually created. Patches with more overlapping members are considered more strongly connected and are placed closer together in the quilt visualization.

### Patches (nodes table)

Every community, collective, band, venue, or group is a patch. Patches differ not by "type" but by **governance complexity**:

- A band: invite-only, all members are admins, no proposals or governance docs needed
- A venue: open membership, has organizers and members, uses proposals for decisions
- A coalition: approval-required, full governance with charters and proposals

The governance features (proposals, governance docs) are available to all patches but optional. The `membership_policy` field drives access control.

Governance docs (charters) carry their own per-document visibility — `members` (the default for a new doc) or `public` (docs/adr/036). Publishing is a deliberate act at Governance → Documents, not the state a doc is born in. Only public docs federate, and amendment proposals withhold the mirrored charter text (`proposed_body`, `current_doc_content`) from viewers who can't read the target charter. `nodes.visibility` is a separate, patch-level thing: private keeps a patch off the quilt, search, the map, public feeds, and federation, but a direct link still opens its page.

The **lining** is the exception to all of the above (docs/adr/037): `governance_docs.kind='lining'`, identified by column not title, project-owned (text ships in the binary — `internal/governance/lining.go` holds the versioned lineage; no instance override, fork the repo instead). Pinned public, title immutable, undeletable, body changed only by amendment proposal. A patch whose lining matches no shipped version is **diverged** — it wears a public "Amended lining" badge and can be filtered out of discovery by per-user setting (`users.hide_amended_linings`) or instance policy (`hide_amended_linings` in instance_settings; strictest wins). Stale linings (older shipped versions) auto-update at startup with member notification. Updating the lining's text = appending to the lineage in `lining.go` — a release, not a migration.

### Membership Roles

Three relationships a person can have with a patch:

| Role | What it means | Can do |
|------|--------------|--------|
| **Admin** | Runs the patch | Edit profile, manage members, create events, proposals |
| **Member** | Active participant | Vote on proposals, participate, listed publicly |
| **Follower** | Interested observer | Sees events in feed, calendar and map, no voting rights |

Following is frictionless: anyone can follow any public patch regardless of membership policy.

On an `elected` patch, admin is additionally seated: a **seat** holds the role for a term. See "Governance: Leadership, Succession, and Venue" below.

### Governance: Leadership, Succession, and Venue (docs/adr/051, 052, 053)

**How admins are made** follows `leadership_model` — three models, three mechanics, and Patchwork runs exactly the one the patch names:

| Model | Seats | Terms | How an admin is made |
|---|---|---|---|
| `maintainer` | no | no | designates a successor (`nodes.designated_successor_id`) |
| `meritocratic` | no | no | admins nominate (`proposals.target_user_id`), community ratifies |
| `elected` | yes | yes | calendared election, approval voting over a slate |

A **seat** (`seats` table) is a governed admin position that outlives its holder; `seats.term_ends_at` is the patch's election calendar. Dueness is *derived* from it, never stored — one fact in one place, and what makes staggering a policy rather than machinery. An election is a proposal carrying candidates (`seats_contested > 0`), the one proposal not born voting: it takes nominations first, then votes. **Holdover** is the rule for every way an election can settle nothing — no candidates, quorum unmet, nobody approved — the sitting council stays. No clock ever removes anybody.

**Where decisions happen** is declared per patch and asked twice: `leadership_venue` and `proposal_venue`, each `patchwork` (default) or `elsewhere`. Elsewhere, Patchwork conducts nothing and records an **attestation** instead — a community's statement that it decided this at a venue Patchwork was not. Two kinds: leadership (`attestations` + `attestation_names`) and amendment (`amendment_attestations`). The record may name anyone; the effect lands only on members.

`proposal_venue: elsewhere` removes the ballot and keeps the discussion — a proposal is born `state = 'elsewhere'` with `voting_ends_at` NULL, so nothing resolves it on a clock. The two halves only work together: a patch with both a tally and an attestation would let an admin who disliked where a tally was heading record a meeting result instead.

**How a proposal is decided** follows `decision_method`, and on `admin` the maintainer decides every one and may consult first (docs/adr/092). An admin's proposal is a direct change unless created with `put_to_vote: true`; a member's is born `state = 'awaiting_admin'` with no ballot and no clock; any vote held there is **advisory** — its window closing hands the proposal back to the admin with the tally, and sole-voter early close never fires. `POST /api/v1/proposals/{id}/decide` (`approve` | `decline`, stamps `applied_by` / `declined_by`) and `POST .../open-vote` are the maintainer's verbs, gated on the proposal's *frozen* terms (docs/adr/047), never on the patch's live rules. `POST .../apply` accepts an open proposal only there; on every voting patch the tally is the decision and an admin waits like everyone else. The who-decides matrix in `internal/handler/proposal_admin_decides_test.go` runs every template × every role and is where a template edit that moves power has to say so.

**Never attestable:** the lining (docs/adr/037 — checked by `kind`, not by title) and `governance-rules.json`, which is machine configuration rather than a text anyone adopts. Excluding the rules file closes a two-step route around the leadership gate. On an elsewhere patch a rules change is a **direct change** an admin applies.

### Where a patch is (docs/adr/082)

Three separate fields, and naming one never sets another: the **address** is
prose a person reads, the **timezone** is the clock it keeps, and the **map
location** is a placed marker. Patch Settings groups them under one Location
heading because they answer one question in three units; they remain three
fields because an address never implies a map position.

Where a **gazetteer** is installed, leaving the address field offers a
**suggested placement** — a provisional marker, drawn hollow and dashed, that
becomes a map location only when someone confirms it. Unconfirmed means the
patch keeps its address and stays off the map. Suggestions reach patch
creation and reach settings only for a patch that is not yet placed: proposing
over a marker a human chose is the inversion the confirm step exists to
prevent.

A patch may be in **more than one place**
(docs/adr/2026-12-12-a-patch-may-be-in-more-than-one-place.md), and **no
location is the main one**
(docs/adr/2026-12-12-no-location-is-the-main-one.md). A patch's locations
are one list of equals, each a name, an address and an optional marker,
with the same rule per location. Storage is a separate matter: the first in
the admins' order lives on `nodes` (`location_label`, `address`, `latitude`,
`longitude`), where every older reader looks, and each later one is a
`node_locations` row. `locations` on `GET /api/v1/nodes/{slug}` and on every
`/nodes/tree` row is the whole list in order, always an array, the first
with an empty `id`; the paged `/nodes` does not carry it. `PUT
/api/v1/nodes/{slug}/locations` takes the whole list (first entry onto the
patch, the rest kept by `id`, added without one, removed when left out; at
most ten; empty clears the patch's address and marker), from the patch's own
admins only, so never on an unclaimed patch and never from an instance admin
with no role there. **An id names a row, not a place**: moving a location to
the top ends its row. The editor is `LocationsEditor` in Patch Settings, the
patch page lists them in About, and the map draws a marker for each
(`web/src/lib/patchLocations.js` is the one place the list is read). The
table travels in both seamrips.

### Suggested tags (docs/adr/114)

A patch admin may propose a word the vocabulary does not have, from patch
creation and from Patch Settings. It is a `pending` row in `tags`: the patch
wears it at once and only that patch's admins can see it, so nothing filters,
derives a motif, attracts patches on the quilt or federates until an instance
admin approves. Approving publishes it on every patch waiting on it, since
what is reviewed is a word and not whether one patch describes itself
honestly. Declining spends the word, and an admin can still create it outright
later. This amends ADR 021, which held that only instance admins change the
list; the curation stays theirs, and a suggestion is how a word reaches them.
An instance admin never suggests: the same field in `TagPicker` creates the
tag outright through `POST /admin/tags`. In Patch Settings a suggestion is
sent the moment it is made, not with Save tags. It used to wait for that
save, so a suggestion nobody saved never reached the queue, though its chip
looked like it had. The field appears only where the caller sends what is
typed (`onSuggest` or `deferSuggestions`) or to an instance admin, so the
listing-submission pages, which never suggest, show it to nobody else.
Those pages ask instead for "A tag you couldn't find", a note for the
reviewing admin that writes no tag row
(docs/adr/2026-12-09-a-suggestion-can-name-a-word-the-list-lacks.md).

### Inferred Threads & Placement Affinity

A **thread** — the user-facing connection concept — is inferred from shared admin/member overlap only; followers don't create threads. **Placement affinity**, the internal weight table the quilt layout runs on (`internal/handler/tree.go`), is broader: shared admins/members ×3, shared event participation ×2, shared followers ×1, plus a weak shared-tag term (mass-scaled toward the larger patch's member count, capped below one shared member) so brand-new patches with no people-overlap still land near their kind. Tag attraction is a placement detail, never a thread. A membership its holder has hidden (`memberships.visible = 0`, docs/adr/006) counts toward none of the people-derived terms: the shared-member, shared-follower and shared-event-participation queries all exclude a hidden row on either side, so a public, unnormalized score can't move by a fixed amount when someone hides themselves (docs/adr/2026-09-18-a-hidden-membership-does-not-place.md). `member_count`/`follower_count` stay unfiltered on purpose (docs/adr/095): a count says how big a patch is, affinity says a specific overlap exists. The tree endpoint returns these links and the frontend layout engine places strongly connected patches adjacently in the quilt treemap.

### User Profiles & Membership Visibility (ADR 006)

People have public profile pages at `/users/{username}` — name, avatar, bio, and visible memberships with role chips (the contributor ladder made legible). Follows never appear on profiles. Each membership has a per-membership visibility switch owned by the member: one switch controls both whether the membership shows on the profile and whether the person shows in the patch's public member list — the two surfaces never disagree. The patch has a switch of its own (docs/adr/095), and the two answer different questions: "may this patch be enumerated" belongs to the patch's admins, "what am I in" belongs to the person, so the patch's setting governs its own list, glimpse and tab and stops at `/users/{username}`. It subtracts only. Hidden memberships remain visible to that patch's admins/members inside the workspace. Memberships never federate (AP actors carry identity only). There is deliberately no instance-wide people search — people are discovered through patches.

### Patch Appearance (ADR 004, ADR 029) and how a tile is drawn (ADR 066, amended 2026-12-09)

Patch admins choose their tile's look on the quilt: a **block** — curated (named quilt pattern — Pinwheel, Ohio Star, Log Cabin…) or **drafted** in the block drafter (grid 1×1–10×10, ≤24 seams between wall anchors, pieces colored by bundle slot — docs/adr/029) — plus a rotation and a **bundle** of 1–6 fabrics off the curated fabric wall (`web/src/lib/fabricWall.js`; the classic palettes are pre-cut bundles). All stored as JSON in `nodes.appearance` (migration 018 replaced the old `theme` column); a drafted block is inline data, not an entity. Unset appearance = hash-assigned from the patch ID (stable but not chosen). Bundle slot 0 (= palette primary) is the patch's identity color on cards and labels. Chosen at creation on the Appearance step, a preset already picked or a block drafted there (docs/adr/2026-12-04-a-patch-is-made-in-four-steps.md), and edited at Patch Settings → Appearance. Moderation: the `reset_appearance` report action nulls a patch's appearance — the quilt decides again.

**What a patch chooses is separate from how the quilt draws it** (docs/adr/066). The line two neighbouring tiles share is a **tile seam** (plain "seam" is the block drafter's, sewn *within* a block — CONTEXT.md disambiguates), and it belongs to the boundary, not to either tile: the wobble comes from a lattice both neighbours read (`web/src/lib/quiltCloth.js`). Tiles no longer meet on it. They stand a 5 px **tile gap** apart with the page showing through (docs/adr/2026-12-09-tiles-stand-a-small-gap-apart.md, `web/src/lib/quiltGap.js`): each block is stretched onto an *inset* of its own lattice field, so both neighbours step back from one curve, cannot overlap, and the gap follows the wobble. **A gap is cut from the lattice, never painted over it**; the painted version was tried and covered the fabric. The gap is screen pixels, held by re-cutting the fabric when the zoom crosses a power of two, so a zoom is still a transform. Each tile has its own edge for the ink, bevel and light, and there is no binding. `?quiltx=` on the quilt's address tries the alternatives that were not adopted (`gap0` is the old shared seam). Blocks stretch onto that lattice instead of being drawn square and clipped — clipping left the fabric short of 23% of the tile boundary. **The quilt draws lean** (docs/adr/2026-12-11-the-quilt-draws-lean.md): the bevel, the raking light, the fold image and the wobble between a tile's corners are off by default, because WebKit repaints the whole quilt on every frame of a gesture and they cost more than they gave; the weave stays and stands down for a pan as for a zoom. `?quiltx=full` draws the quilt as it was, and `shade`, `inshade`, `folds`, `wobble` and `weavepan` bring one back each. Where drawn, bevel, puff and raking light are strokes along each tile's edge, not per-tile layers; folds bend the lattice and are shaded from the same height field. The layout's placement keeps a running affinity total and the last layout sewn is reused, so a load sews once. Two rules worth keeping: **intensity may vary per tile, direction never may** (the old per-tile shadow layer randomized its light *angle*, which cancels the illusion of a surface), and geometry is batched **by paint within a spatial chunk** — merging the whole quilt into one path per colour cut nodes 84× and moved the frame time not at all, because a path is only culled when its bounding box misses the viewport.

## Naming Convention

Backend uses generic terms. UI uses textile vocabulary:

| Backend | UI (Textile) |
|---------|-------------|
| Node | Patch |
| Event | Event ("pin" retired — docs/adr/027) |
| Instance | Patchwork |
| Proposal | Proposal ("baste request" retired) |
| Governance Doc | Charter ("lining" names only the shared baseline charter) |
| Fork | Seamrip |
| Inferred connection | Thread |

All code, variable names, database columns, and API endpoints use the backend terms. The Svelte frontend handles the mapping to textile vocabulary. The full canonical glossary — including shell/navigation terms (global bar, context crumb, workspace, scoped finder) and appearance terms (tile, palette, block, identity color) — lives in `CONTEXT.md`; when in doubt about a word, that file wins.

**Removed concepts:** Stitches (child nodes), explicit Edges (manual connections), Moderator role, "Pin" as the UI word for events (docs/adr/027 — it collided with map pins and pinned posts; the UI says "event"), "Baste request" as the UI word for proposals and "Lining" as the generic word for governance docs (the UI says "proposal" and "charter"; "the lining" survives only as the name of the shared baseline charter). See "Design Rationale" below.

## Database

SQLite. Every connection must set these PRAGMAs on open:

```sql
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;
PRAGMA foreign_keys = ON;
PRAGMA cache_size = -64000;
PRAGMA wal_autocheckpoint = 1000;
```

On startup (before opening the pool): `PRAGMA integrity_check;` and `PRAGMA wal_checkpoint(TRUNCATE);`

All IDs are UUIDv7 (time-sortable). All timestamps are ISO 8601 TEXT. All list endpoints use cursor-based pagination (not offset).

## Auth Model

Three auth paths, zero passwords:

1. **Invite link** (primary for grassroots): admin generates a single-use URL, shares out-of-band (Signal, flyer, etc). User clicks, creates account, enrolls passkey. No SMTP needed.
2. **Magic link** (requires SMTP): user enters email, receives link, clicks to auth.
3. **Passkey** (returning users): WebAuthn ceremony, no network dependency.

SMTP is optional. Without it, invite links + passkeys still work (magic links print to the server log for local dev). Patchwork states it plainly on the admin panel's Overview but doesn't refuse to start.

Bootstrap: the first account created on a fresh instance automatically becomes the instance admin (`internal/auth/bootstrap.go`).

Deletion leaves a **tombstone** (docs/adr/086): an account is never removed from `users`, because a community's record cannot lose the voter behind a vote or the author behind a proposal. `deleted_at` marks the row, identity is emptied, the username is retired rather than freed, and anything that joins `users` for a display name must substitute through `displayNameExpr`/`usernameExpr` — writing `COALESCE(u.display_name, u.username)` by hand on a new surface leaks a retired handle and nothing will fail.

## API

REST at `/api/v1/*`. JSON bodies. Auth via HTTP-only Secure SameSite=Lax session cookie. All mutations require auth. Public reads are unauthenticated.

**Authorization is decided in the handler, and a test walks the table to prove it.** There is no role gate at the router beyond `AuthRequired`/`AdminRequired`/`RequireNodeRole`: the real rules live in helpers like `seatRoom`, `maintainerDecidable` and `electedHere`, because they are per template and per venue and would lose their meaning as a middleware. The cost is that a check is invisible from the route table, so a new route ships with no coverage unless somebody writes it one. `cmd/patchwork/routes.go` holds the registrations as an enumerable table, and `TestEveryMutatingRouteRefusesAStranger` sends every non-GET route two requests, one anonymous and one from a signed-in person holding no role on the patch, and requires 401, 403 or 404 (404 where the room hides its existence, docs/adr/081). A route that accepts either caller fails the build until it is named in `openToAnyone` or `openToAnySignedInUser` with a one-line reason, the way `internal/seamrip` keeps its stays-behind list. **Add a route, add a fixture row if it takes a path parameter the walk has no id for:** the test fails loudly rather than fabricating one, because a request that 404s on a missing row never reaches the check. `AddReaction` and `RemoveReaction` (`POST`/`DELETE` on `/api/v1/comments/{id}/reactions[/{emoji}]`) are how this walk earns its keep: it found both answering a roleless signed-in caller, resolved the comment to its proposal to its patch, and applied the same gate `CreateComment` beside them already ran — membership, then `follower_permissions.proposals` — so neither is in the allowlist any more.

Key endpoints:
- `GET /api/v1/nodes/tree` — flat list of patches with member/event counts, sorted by member-affinity for treemap rendering
- `GET /api/v1/nodes/{slug}` — single patch detail
- `POST /api/v1/nodes/{slug}/join` — join or follow a patch (body: `{"role": "follower"}` for follow). A member join may carry `visible`, the join sheet's listing choice (docs/adr/2026-12-07-joining-says-where-you-are-listed.md): the member's own switch (docs/adr/006), written **before** the membership so nobody is listed for a moment and then hidden. Absent changes nothing, a follow ignores it, and a refused join moves no row. The sheet states the patch's `public_member_list` beside it and never chooses from it; signup says the profile is public through one `PublicProfileNote` on both doors
- `POST /api/v1/nodes/{slug}/leave`, `POST /api/v1/nodes/{slug}/withdraw` — **two verbs, and they stay apart.** Leave takes an `active` row; withdraw takes a `pending` one and refuses everything else. Nobody admitted a requester, so there is no community to exit and no admin decision to undo — the split is what lets the audit log tell `membership.withdraw` ("changed their mind before anyone answered") from `membership.leave` ("was here and left"), and keeps a patch's record from showing departures by people who were never members. Withdraw clears `join_message` the way rejection does, notifies nobody, and is scoped to the caller's own row: an admin turning a request down is `UpdateMember`'s reject, which is a decision and is logged as one. Note that a pending row carries `role='member'`, so **client code must read `status` before `role`** — see `web/src/stores/memberships.svelte.js`
- `PATCH /api/v1/nodes/{slug}/members/{userId}` with `status` `removed` or `banned` (+ optional `banned_until`), and removal proposals — **removing and banning are two acts, and who does either follows `decision_method`** (docs/adr/2026-12-03-a-member-is-removed-the-way-the-patch-decides.md). A removal leaves the row `left` (the door stays as open as it is for anyone); a ban closes every door, following included, until `memberships.banned_until`, which the hourly `LiftEndedBans` lifts to `left`, never back to a membership. An admin acts directly only on an `admin` patch or one whose `proposal_venue` is `elsewhere`, and bans a follower directly everywhere; on a voting patch the direct act is a 409 and removal is a `membership` proposal carrying `removal` (`remove`|`ban`), `ban_days` and optionally `interim_ban`, which bans at once and fixes a 48-hour vote that restores the person if it does not carry. Its frozen terms carry `subject_recusal: true`; `ratifyNomination` refuses anything with `removal`, so a carried removal can never promote; and it is the room's on every surface even on a public record (`canReadProposal`, `proposalFederates`). No instance-admin bypass. Every act that ends an admin's role (removal, ban, demotion, leaving) frees their seat via `vacateSeatsOf`
- **"Not following yet"** (issue 579) is a list lens, not an API parameter: the patch list (`SocialHome`) and Discover offer a signed-in reader one toggle that hides the patches they follow, belong to or run (`web/src/lib/notFollowing.js`, state beside the in-view lens in `stores/quilt.svelte.js`). It needs no server narrowing because both surfaces read `GET /api/v1/nodes/tree`, which is not paged and states `viewer_standing` on every row, and Discover's second opinion is the membership store, which walks every page. **If either surface ever moves to the paged `GET /api/v1/nodes`, the lens has to become a parameter there**, or it narrows twenty rows. It narrows the list and never the canvas, is suspended on My Quilt (where it could only empty the list), is absent signed out, and a patch followed under it stays listed until the lens is next pressed
- `GET /api/v1/nodes/{slug}/invites`, `PUT|DELETE /api/v1/nodes/{slug}/invite-link`, `POST /api/v1/nodes/{slug}/invite-emails`, `DELETE .../invite-emails/{id}`, `GET /api/v1/patch-invites/{token}`, `POST /api/v1/patch-invites/{token}/accept` — **a patch can be joined by a link** (docs/adr/2026-12-10-a-patch-can-be-joined-by-a-link.md), the patch-scoped invite docs/adr/001 deferred. A patch's admins (`invitationRoom`: a 404 for everyone else, roleless instance admins included) hold one reusable **invite link** (1, 7 or 30 days, never "never"; PUT replaces it, DELETE turns it off) and may have the quilt **email** single-use invitations in a fixed message (`patchInviteMail`; ten addresses a request, fifty open a patch, a per-account ration; 409 without a mail relay). **A link never admits, never makes an account and never carries a role.** The GET is public and spends nothing; the membership is made by the signed-in person's POST, which writes an open invitation onto their row and calls `acceptInvitedRow`, so there is still one write that makes a member out of an invitation. It skips approval and never a ban (403), and a moved patch makes and honours none. On a quilt that takes new accounts by invitation only the link therefore admits existing accounts alone. The email route never looks an address up, so it cannot say whether one has an account, and no address reaches the audit log. A link row keeps its token readable (admins copy it again); an email row keeps only the hash and is deleted when used, taken back or expired. `patch_invites` stays behind in a seamrip and is kept on account deletion. The SPA page is `/join/{token}`; the Invite button is on the Members page, for the patch's admins
- `GET /api/v1/users/{username}` — public user profile (visible memberships only)
- `PATCH /api/v1/users/me/memberships/{nodeId}` — the one switch a member owns on their own membership: `visible` (docs/adr/006). Contact sharing is **not** here any more (docs/adr/083 superseded 080): it is per item and per patch, at `GET|PUT /api/v1/nodes/{slug}/contact-shares`, a PUT of the whole set the caller's items may be read by in that patch. The items themselves live at `GET|POST /api/v1/users/me/contact-items` and `PATCH|DELETE .../{id}`, plus `DELETE .../{id}/shares` — the one item-first write there is, because item-first writes may only reduce exposure and a per-item picker of every patch you are in is the share-with-everything the design refuses, wearing a checkbox. **There is deliberately no rule anywhere**: nothing is shared by a default, a standing choice, or an act of the app, so a patch joined later starts shared with nothing and a promotion grants nothing.
- `patch_name` on `PATCH /api/v1/users/me/memberships/{nodeId}` (the member sets it, `""` clears) and on `PATCH /api/v1/nodes/{slug}/members/{userId}` (a patch's own admin may only clear it) — **a person may go by another name in a patch** (docs/adr/2026-12-08-a-person-may-go-by-another-name-in-a-patch.md). Presentation, never a pseudonym: the name still links to the profile and the username sits beside it. It is shown wherever a person is named *as a participant in that patch* and nowhere about the account (profile, admin screens, instance report queues, ActivityPub). **`patchNameExpr(alias, nodeExpr)` beside `displayNameExpr` is the one place the rule is written** (`nameInPatch`/`personNameIn` are the same rule for Go sentences): a query on a patch's own surface uses it, and `TestPatchScopedSurfacesNameMembersThroughThePatchHelper` lists the files held to that. `display_name` on the members list is already the name shown there; `patch_name` beside it says whether the member set one. Only an active member or admin holds one, and a trigger on `memberships` clears it when the row stops being that, so no exit path has to remember. A name and a title are cleaned by `cleanShownText` (NFKC, invisible characters dropped) and compared by `foldShownText` in Go, never by `COLLATE NOCASE`; lookalikes from another script are not caught. A row held out by an interim ban keeps both until its vote settles. Refused (409) when it matches another member's patch name, account name or username, or the patch's own name, and (400) when it is a role word
- `title` on `PATCH /api/v1/nodes/{slug}/members/{userId}` (a patch's own admins set or clear it), `title: ""` on `PATCH /api/v1/users/me/memberships/{nodeId}` (the holder removes theirs and may never set one), and `PUT /api/v1/nodes/{slug}/seats/{id}/title` — **a title is a label and never a power** (GitHub issue 551; `internal/handler/titles.go`). "Treasurer", "Booking": at most 40 characters, never one of the three role words. A membership's title belongs to that membership and a trigger clears it when the membership ends; a seat's belongs to the chair, outlives its holder and sits behind `seatRoom`. It is returned as `title` on the members list, on a profile's `memberships`, on `GET /api/v1/me/nodes` and on each seat, always on a row the roster gates (docs/adr/006, 095) already decided to hand over, so it shows nowhere the membership does not. The columns are `title_label`, a name nothing else uses, so that `TestNoHandlerBranchesOnATitle` can hold the rule: the column is read only in the listed files, never compared, filtered or sorted on in SQL, and no Go condition reads a stored title. **The moderator role stays removed; a title a handler checks is that role coming back.** Both travel in a seamrip with their rows
- `suggest_tags` on `POST /api/v1/nodes` and `PATCH /api/v1/nodes/{slug}`, `DELETE /api/v1/nodes/{slug}/suggested-tags/{name}`, plus `GET /api/v1/admin/tag-suggestions` and `PATCH /api/v1/admin/tag-suggestions/{id}` (`approve` | `reject`, with an optional `name` that renames before approving) — **suggested tags** (docs/adr/114), which amends docs/adr/021's instance-only vocabulary. A suggested tag is a `pending` row in the one `tags` table, worn by the proposing patch from the moment it is proposed and returned as `pending_tags` **only to that patch's admins**; `tags` still means the approved, public list to every reader. An unknown name inside `tags` stays a 400 everywhere, including `POST /api/v1/submissions`, which never suggests: if a lookup miss meant "coin this", a typo would become vocabulary. What a listing suggestion carries instead is `missing_tags`, a free-text note (at most 200 characters) for the instance admin reviewing it, returned on `GET /api/v1/admin/submissions` and cleared when the review ends; it never writes to `tags`, and a listing that publishes without review keeps none (docs/adr/2026-12-09-a-suggestion-can-name-a-word-the-list-lacks.md). `setNodeTags` scopes its delete to approved ids, because the settings form spreads `node.tags` back into a wholesale PATCH and would otherwise destroy the patch's own suggestion; withdrawing is the explicit DELETE. Rejecting keeps the row so the name is spent, and `POST /admin/tags` resurrects a pending or rejected name rather than colliding with `UNIQUE`. Approving may rename, so approving may merge onto an approved, rejected or pending row. Names are normalized server-side on every write path (`tags.name` also carries a `COLLATE NOCASE` unique index), and the queue travels in an admin seamrip but never a member one
- `GET /api/v1/nodes/{slug}/members` — gated by the patch's **public member list** setting (docs/adr/095): `nodes.public_member_list` is `nobody` (the default since docs/adr/2026-09-18-the-default-should-match-the-assumption.md), `admins` or `everyone`, and for anyone outside the room it is ANDed with the member's own `visible` switch — it can only ever subtract, never reveal somebody who hid. A follower is an outsider here. The payload states the setting back, because a client that only sees an empty array cannot tell "no members yet" from a withheld list, and those two want opposite copy. `member_count` is the one filter it deliberately skips: the quilt sizes a patch's tile by member count, so this control withholds identities and never the number. It also carries `contact`, the items each member shares **into this patch**, only for a viewer who is an active admin/member of it — not for an instance admin holding no role there. That listing is **paged like every other**, so a client that ignores `next_cursor` shows 20 people and hides everyone below them, contact items included. It also sends `member_count` and `follower_count` counted across all matching active rows without the visibility gate (matching `GetNode` and `/nodes/tree`, while the admin-only `?status=pending` queue counts pending requests), so a header states the patch's true size rather than the loaded page size.
- **A new table joins no cross-cutting list on its own.** Account deletion (`internal/handler/account_deletion.go`), `make import`, and the seamrip spec each keep their own, and only the seamrip one fails the build when you forget (`TestEveryTableHasABoundaryDecision`). `contact_items` was missed by the first two: deleting an account left the card behind, because docs/adr/086's tombstone means ON DELETE CASCADE never fires, and importing a pre-068 archive lost every card silently. Both are fixed; the pattern is not.
- **A paged list is read past its first page, or asked a narrower question.** Every list handler that calls `parsePaginationParams` is in `web/src/test/paged-endpoints.json` (`TestPagedEndpointListMatchesTheHandlers` fails until a new one is), and `every-paged-read-pages.test.js` requires each frontend `api(` GET of one to read `next_cursor`, send `from`/`to`, `search` or `limit=1`, or sit in its `ALLOWED` list with a reason. `lib/pages.js` `allPages` is the walk. A search box searches on the server: events, proposals, members, `admin/reports` and `admin/submissions` take `search` (title or name, `LIKE` with the term's own wildcards escaped, ASCII case folding only), and the finder's `search` prop asks them per query, because a page filtered in the browser can only find its own twenty rows.
- `DELETE /api/v1/users/me` — self-serve account deletion (docs/adr/086). Step-up gated and confirmed by typing the username. **Erases the person, keeps the acts**: the `users` row stays as a tombstone (`deleted_at`) so every RESTRICT FK holds and every vote still has a voter, identity columns are emptied, and rows that are the person alone are deleted — sessions, passkeys, recovery codes, notifications and prefs, every membership, connected/remote quilts, the label entry, open claims, standing candidacies. The username stays on the row so it can never be re-registered; the profile 404s, the AP actor 410s, and every API surface substitutes "Deleted account" in SQL (`internal/handler/deleted_accounts.go`) so no component can leak the handle. Refused (409, with the patches listed) while the person is the only admin of any patch, and refused for the last instance admin. Audited `user.deleted`
- `GET /api/v1/events` — **omitting `from` means upcoming.** The list sorts `starts_at` ascending, so an unbounded list would be a patch's *oldest* events; three surfaces headed "upcoming events" shipped that bug at once. Pass `include_past=true` for the whole calendar (workspace calendar, scoped search, "any events yet" probes). An explicit `from` always wins, including one in the past. Date-only `from`/`to` are widened to the instants they mean, in UTC (docs/adr/045). `scope=my` narrows to the caller's own patches, defined exactly as `PersonalICSFeed` defines My Quilt — every active relationship including follower, confirmed event links carried along, members-only events only for a member/admin of the event's own patch. The quilt (`/nodes/tree`) and the map (`/nodes`) take the same parameter; all three surfaces of docs/adr/035 must answer the scope switcher or "My Quilt" silently means "everything" on the one that doesn't
- `POST /api/v1/events` — members/admins post directly; anyone else submits for review (`status: pending_review`) per docs/adr/026; trusted contributors (users flag) post directly to unclaimed patches. An event names **who it is for** — `visibility` is `public`, `followers` or `members`, and the patch's `follower_permissions.events` is a ceiling read down over it in Go on every read path, never written to the row (docs/adr/2026-09-19-an-event-says-who-it-is-for-within-what-the-patch-allows.md); a non-member's submission is always `public`, because a stranger does not place an event inside a patch's private calendar. `event_url` is the event's **own page out on the web** (docs/adr/079) — tickets, the venue's listing — distinct from the Patchwork permalink and from an `event_link`. http(s) only, checked at every write path *and* at every parser, because it is rendered as an href and a feed is somebody else's input
- `admission` on events, **an event may say it is paid** (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md): `paid`, or NULL for unsaid, and `null` on the wire, never absent. **Unsaid never means free, and there is no `free` value**: it was built and the owner cut it the same day, along with a three-way question on the form. No price and no currency either. The form asks with one "Paid event" checkbox (unticked sends `null`), the CSV door takes an optional `admission` column, and a repeating event's template carries it (`event_series.admission`, to every date, reached by a series edit like any other template field); **an importer never says**, so the sync writes nothing to it on insert or afterwards and `TestItemHasNowhereToPutAPrice` fails if a parser's `Item` grows a field for it. On a PATCH absent keeps and `null` or `""` clears; a co-host may set or clear it. It is a word in a text column with no CHECK, not a boolean, because the proposed docs/adr/2026-11-02 names this column and more values for it, so `internal/handler/event_admission.go` is the one place the set is written and every door that writes the column goes through it. **It is shown on the event page only**, beside `event_url`: no list row and not the events embed, though list rows still carry the field. Not in the ICS or RSS feeds and not federated. It travels in both seamrips and the personal export
- `repeat` on `POST /api/v1/events`, plus `GET|PATCH|DELETE /api/v1/event-series/{id}` — **repeating events** (docs/adr/2026-12-04-a-repeating-event-is-a-rule-that-makes-real-events.md), which supersedes docs/adr/101's withdrawal for events a patch writes itself. A series (`event_series`) is a rule and a template, and **its dates are ordinary `events` rows**, materialized inside the importer's 90-day `Horizon` at creation and by the hourly pass (`internal/eventsource/series.go`), so no list, count, feed or map knows a series exists. `repeat` is an object (`freq` of `weekly` | `monthly_date` | `monthly_weekday`, `interval`, `weekdays`, `ordinal`, `until`), never an RRULE; the retired `recurrence` label is still a 400. The first date must be one of the rule's own, and a rule that puts nothing on the calendar is refused. An occurrence is keyed by its **local date** (`events.series_occurrence`), so moving the time rewrites rows in place and their addresses survive. `PATCH` or `DELETE` on one date through the event routes takes it out of the series (`event_series_skips`); a series edit reaches only dates that still follow it and have not started; ending keeps what already happened. A series `PATCH` carrying `from` (a local date) changes that date and the later ones only: the old rule is ended the day before and the answer is a **new** series, with the later dates handed over in place. A patch zone change that keeps instants pins the series to the zone its rule was written in (`pinSeriesOf`), because a rule read in another zone stops describing its own dates. Who may stand a rule is `seriesEditable`, narrower than who posts directly: members and admins of an active patch, and on an unclaimed one the trusted contributor or an instance admin. **A suggestion is one date**, and an instance admin with no role on a held patch gets a 404 (ADR 115's end state, built in). `GET /api/v1/events/{id}` carries `series_id` and `repeat`; lists do not. A list row carries only `repeats` (`{freq: weekly|monthly, interval}`), read from the row's own `series_id`, so an imported event, a date taken out of its series and a date kept after its series ended say nothing (docs/adr/2026-12-09-a-list-row-may-say-it-repeats.md); `EventRowFacts` draws it on every surface that lists event rows. Creating a series federates its first date only and notifies nobody
- `PUT|DELETE /api/v1/events/{id}/going` — **going is a mark on your own calendar** (docs/adr/2026-12-08-going-is-a-mark-on-your-own-calendar.md), which amends docs/adr/093's "there is no RSVP". A signed-in person who can read a published event that has not ended may mark it (404 for anything they cannot read, 409 once it is over); taking it back always answers 200. The mark puts the event on their `scope=my` list and personal ICS feed whatever their relationship with its patch, while `canReadEvent` still holds, asked at read time. **No endpoint returns who is going, to any role, and neither verb writes an audit line**, because instance admins read that log. `GET /api/v1/events/{id}` carries `viewer_going` (list rows too) and, only for an admin of the event's own patch or of a co-host patch with edit rights (`hostsEvent`, which deliberately does not wave an instance admin through), `going_count`, the exact number from zero up (the owner chose exact over a banded "a few", so with one mark a host may guess who; the promise is about names). It never federates, notifies nobody and does not feed placement affinity. `SweepGoing` deletes a mark 30 days after its event; the table is purged on account deletion, exported as `events_going`, and stays behind in a seamrip. `TestNoEndpointNamesWhoIsGoing` fails on any new file that touches `event_going`
- `PATCH /api/v1/events/{id}/review` — approve/reject an event submission (instance admin for unclaimed patches, patch admins for active)
- `POST /api/v1/events/{id}/links` (`can_edit` optional), `PATCH /api/v1/events/{id}/links/{nodeId}` (`{"can_edit": bool}`), plus confirm and `DELETE` — **co-hosts** (docs/adr/032, amended by docs/adr/2026-10-19-co-hosts-read-as-equals-and-the-owner-can-share-the-pen.md). The event form chooses them at creation and when editing and saves them as link requests through the unchanged two-consent handshake; the event page names every confirmed co-host on one "Hosted by" line. Only the owner's side grants or revokes edit rights, a linked-side request carrying `can_edit` is refused rather than downgraded, and a grant on a pending link does nothing until it is confirmed. **Co-hosting is for public events:** granting `can_edit` on an event whose stored visibility is not `public` is a 409 at both doors (revoking never is), and the form shows the co-hosts field only while the event is Public, because "Hosted by A and B" is a public statement on two calendars, a link never widens who reads an event so a grant there would be dead, and letting it widen reading would break the room boundary. A plain link on a non-public event is still accepted by the API (docs/adr/032), so confirming one 404s for a co-host who cannot read it; refusing that request is a deferred follow-up. A co-host holding them edits through `UpdateEvent`'s `coHost` door: every field but `visibility` (the stored value sent back passes, any change is a 403), never `DELETE`, never an imported event, and never an event its tier hides from them (a link does not widen who reads it). `GET /api/v1/events/{id}` answers `viewer_co_edits`, and `can_edit` on a link is stated only to its two sides; a member seamrip blanks `can_edit` (to 0) and `requested_by` (to the system user) for an exporter who administers neither side
- `GET /api/v1/admin/event-submissions`, `GET /api/v1/nodes/{slug}/event-submissions` — the two review queues
- **The trusted-contributor grant has a scope** (docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md): `users.trusted_contributor` is the quilt-wide grant and `node_trusted_contributors` the per-patch one, and every gate that is about one patch (event create/edit, CSV upload, the link handshake, event sources) reads `userTrustedOn`, never the flag. `GET /api/v1/nodes/{slug}` answers `viewer_trusted` beside `is_unclaimed`, at the top of the payload and not on the node. A quilt-wide grant also skips listing review: `POST /api/v1/submissions` publishes that person's suggestion as unclaimed at once. A suggestion may carry `feed_url`, probed synchronously and parked in `nodes.suggested_feed_url` until `PATCH /api/v1/admin/submissions/{id}` approves with `grant_trust` and `attach_feed` (both default true), which is where the per-patch grant is ordinarily given. Both outcomes notify the suggester
- `GET|POST /api/v1/users/me/trust-request`, `GET|PATCH /api/v1/admin/trust-requests[/{id}]`, `POST|DELETE /api/v1/admin/users/{id}/trusted-patches[/{nodeId}]` — a **trust request** names a scope (patches, or `all`) and is answered at whatever scope the admin judges right, wider or narrower; requested and granted are two facts in the audit line. One open per person, a 30-day cooldown after a decline, moot when every named patch is claimed (swept lazily on read and before a new ask). `GET /api/v1/nodes?status=unclaimed` feeds the picker. None of the three tables travels in a seamrip
- `GET|POST|DELETE /api/v1/nodes/{slug}/trusted-contributors[/{userId}]`, `grant_trust` on `PATCH /api/v1/events/{id}/review`, `POST /api/v1/users/me/trust-request/withdraw`, and the SPA page `/patches/{slug}/contribute` — **trust is given by whoever would have reviewed** (docs/adr/2026-12-07-trust-is-given-by-whoever-would-have-reviewed.md), which amends the record above: the grant is no longer worth nothing on an active patch. There it is that patch's own admins' to give (a row with `source = 'patch'`), and it opens three things for the holder's **own, public** events: posting directly, making an event repeat, and editing or ending what they made. Feeds, CSV upload and the link handshake stay with the patch's admins. **The quilt-wide flag is never read on an active patch**: `userTrustedByPatch` asks for the patch's own row, `userTrustedOn` is still the unclaimed-patch question, and `viewerTrustedOn` picks between them by status, which is what `viewer_trusted` answers. A tier other than public is refused (403) from somebody posting on the grant, an event or series the patch's admins move inside the room pauses the holder's edit until it is public again, and an instance admin with no role there neither gives nor revokes it (403, docs/adr/115). The ordinary way it is given is `grant_trust: true` on an approval, answered in `trust` (`granted` | `already_trusted` | `already_member`), and the patch's queue states each suggester's `submitter_standing` so the card offers it only on `none`. **A membership replaces the grant and a ban ends it** (`dropPatchTrust`, called from every path that makes an active member and from `banMembership`): add a new way to become a member and call it, or a row left behind comes back to life the day the person leaves. Revoking tells nobody and leaves their events and series on the calendar. `GET /api/v1/auth/me` lists these patches as `patch_trusted_on`, apart from `trusted_patches`, because the unclaimed list is who a person may speak for and this one is not. A trust request can now be withdrawn by its asker (`status = 'withdrawn'`, message cleared, nobody told, no cooldown), so asking takes a per-account rate limit (three, then one an hour). The page answers "how do I add this patch's events without review" by state: the trust ask on an unclaimed patch (`TrustAsk`, the same component the event form uses, with no scope picker on the page), joining by `membership_policy` on an active one (`JoinToPost`). Asking an active patch for the grant is deliberately not built
- `POST /api/v1/nodes/{slug}/claim`, `GET /api/v1/nodes/{slug}/claims/mine`, `POST /api/v1/claims/{id}/{verify|withdraw|resend-email}`, `GET|POST /api/v1/claims/verify-email` — claiming an unclaimed patch (docs/adr/030): concurrent claims (one open per user per patch), self-verification (DNS / meta tag / email) anchored on the vetted `nodes.verification_domain`, admin review via `GET/PATCH /api/v1/admin/claims`. `GET /api/v1/nodes/{slug}` sends an instance admin `pending_claims` on an unclaimed patch, and nobody else: the patch page offers an admin the claim like anyone (an admin can run a place too) and "Review claims" only when that count is above zero
- `PUT /api/v1/nodes/{slug}/contact`, `GET /api/v1/nodes/{slug}/intro`, `POST .../intro/{preview|send}`, `GET|PATCH /api/v1/admin/outreach`, `DELETE /api/v1/admin/outreach/template` — intro emails to unclaimed patches' owners (docs/adr/2026-10-16-a-page-made-for-someone-tells-them-so.md). The contact (`contact_email`, and `contact_url` for a link to message them on, usually Instagram) may be entered by a trusted contributor the grant reaches; preview, send, and the backlog are instance-admin only, because the message goes out on the quilt's domain. Preview classifies the site with one fetch (`eventsource.Classify`) and renders the whole message for a `channel` of `email` or `dm` (default email when both are on file); send records one `intro_sends` row and refuses a second to the same destination unless `resend: true`. A dm is always `delivery: copied` and never carries a token. An email to the verification domain gets a claim link carrying a 30-day single-use token, which `POST /api/v1/nodes/{slug}/claim` accepts as `intro_token` in place of the email leg. `nodes.contact_email`, `nodes.contact_url` and `intro_sends` stay behind at the seamrip boundary
- `outreach_enabled` on `GET /api/v1/instance`, and the SPA page `/patches/{slug}/yours` — **anyone can tell the owner** (docs/adr/2026-12-05-anyone-can-tell-the-owner.md). An unclaimed patch offers every visitor "I know whose it is" (a quiet button under the state line, beside "It's mine"; the line and its actions were split in two when the adder's credit joined it): a ready-made message and one fixed link per patch that the visitor sends themselves. The link carries no token, so it never counts toward a claim, and nothing records who sent it or whether it was opened. It leads to a public page written to the owner that hands them to the ordinary claim. It follows the intro switch, which is why that switch is public now
- `credit_added_patches` on `GET|PATCH /api/v1/auth/me`, `added_by` on `GET /api/v1/nodes/{slug}`, `added_patches` on `GET /api/v1/users/{username}`, `added_by_hidden` on `PATCH /api/v1/nodes/{slug}` — **credit is for adding, never for owning** (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md). The person in `nodes.submitted_by` is a patch's adder and is named only if they turned the switch on (off by default). On, an unclaimed patch says "Unclaimed. Submitted by" with their name and their profile lists what they brought to the quilt. When setup activates a claim the line leaves the patch page (only that patch's admins still read `added_by`, with `added_by_hidden`), the adder gets one `submission.claimed` notification whatever the switch says, and the owner may take the patch out of the adder's list; nobody is told, and `submitted_by` is never cleared. **A list, never a number:** no surface counts, ranks or streaks, with one exception shown to instance admins only, `submitter_added_count` and `submitter_trusted` on `GET /api/v1/admin/submissions`, and nothing is granted at a threshold. Everything is derived from `submitted_by` at read time. Events are not credited yet
- `GET|POST /api/v1/nodes/{slug}/event-sources`, `DELETE|POST .../{id}[/sync]`, `POST /api/v1/events/{id}/detach` — event sources (docs/adr/031): owner-attached calendar feeds (ICS; Squarespace and schema.org-marked events pages auto-detected), synced hourly; imported events publish directly, are read-only until detached. A source carries a **default tier** applied at INSERT only — the one field the sync never refills, because who an event is for is local policy rather than something the feed owns, so a per-event change sticks across syncs and a non-public default stops those events federating. Every parser fills `Item.URL` and the reconciler diffs it, so **adding a field the feed is authoritative about needs no backfill migration** — the next sync sees every row as changed and fills it (docs/adr/079). Detach does not clear it: detach severs provenance, and the link is content. A pasted RSS or Atom feed is never parsed; it is followed once to the site it names, and if that site has a calendar the source's `url` and `type` are rewritten to it, otherwise the error is `NewsFeedError` (docs/adr/2026-12-08-a-news-feed-points-at-its-calendar.md)
- `POST /api/v1/nodes/{slug}/events/bulk` — event upload (CSV door): admin-only batch create, all-or-nothing validation, title+start dedup, silent (no notify/AP burst)
- `GET /api/v1/nodes/{slug}/events.{ics|rss}` — public subscribable feeds per patch, plus `GET /api/v1/tags/{name}/events.{ics|rss}` per approved tag and `GET /api/v1/events.{ics|rss}` for the whole quilt, both exactly what a signed-out reader of the events list sees and sharing the patch feed's UIDs (docs/adr/2026-12-04-a-tag-and-the-quilt-keep-a-calendar.md); `GET /api/v1/feeds/{secret}/events.ics` + `GET|POST|DELETE /api/v1/users/me/feed-secret` — the personal My Quilt calendar behind a regenerable URL secret
- `GET /embed/patches/{slug}/events` — **a patch shows its events on its own site** (docs/adr/2026-12-09-a-patch-shows-its-events-on-its-own-site.md). A page for an `<iframe>`: markup and one inline stylesheet, **no script, no cookie, and the handler never reads a session**, so everybody gets the same bytes. It is laid out as the app's events list is and drawn from Liquid Textile's token values, copied into `embedCSS` (the vendored files are not loaded); its typeface comes from `GET /embed/font.woff2`, the bundled Space Grotesk with the CORS header a sandboxed frame needs. Rows come from `publicNodeEventsSince`, the one query the patch's ICS and RSS feeds also run; do not write a second copy of that rule. Only a public **active** patch answers: private, unclaimed, archived, removed and unknown are one identical 404 that never names the slug. `limit` (1 to 20), `theme` (`light` | `dark`) and `accent` (six hex digits, the identity square beside the patch's name) are the host's, and one that does not parse is ignored. It is registered outside the SPA handler, so the visitor counter never sees it, and the privacy policy's paragraph on embeds is bound to `internal/handler/embed.go` the way the visitor-count one is bound to `usage.go`. It is the only page that may be framed: `middleware.NoFraming` wraps the SPA. The snippet is offered at Patch Settings under the share link (`EmbedSnippet`), and nothing is stored
- `GET /api/v1/admin/export` — zip download of all instance data (admin only)
- `GET /api/v1/users/me/seamrip` — the **member seamrip** (docs/adr/089, docs/adr/012 affordance 2): a zip of the caller's own *view* of the quilt in the import format, so any member can seed a fork without asking anybody. Authed, two per account per day, audited as `user.seamrip`. Which rows leave is not decided in the handler: `internal/seamrip` states a member-view rule per travelling table beside its travel decision, and the export runs the same queries through it. People travel as stubs (id, username, display name, avatar), never emails; no noticeboards, contact cards, claims, or hidden memberships from a patch the caller is not in
- `GET /api/v1/users/me/export` — **personal export** (docs/adr/012, affordance 1): one JSON document of everything about the requesting person, no admin involved. Their `users` row, every membership *including hidden ones* (the visibility switch is theirs, so the hidden ones are too), and their rows from every author- or actor-attributed table — down to their own audit-log entries. Authentication material never travels (credentials, sessions, recovery codes, magic/invite/signup links, `feed_secret_hash`, AP keys): an export is a file that gets copied around, and nothing in it should help anybody get in. Neither does moderation the person *performed* — reviewing somebody else's report is the instance's record of handling a third party, though reports they *filed* are theirs. Session-gated, rate-limited per account, audited as `user.export`, offered at Account settings as "Download my data". Affordances 2 (member seamrip, above) and 3 (`moved_to` pointer, below) have shipped alongside it
- `POST /api/v1/auth/magic-link/open`, the only way a sign-in link signs anybody in (docs/adr/2026-09-28-a-link-knows-where-it-was-asked-for.md). Asking for a link sets a 15-minute `patchwork_signin_request` cookie and binds the row to its hash; the emailed URL is the SPA page `/login/link/{token}`, which spends nothing on load and posts the token here. The browser that asked is signed in; anywhere else gets `{"status":"code"}` and the code to type where sign-in was asked for, with nothing spent; `here: true` is the page's "Sign in on this device" button, which spends the row and so kills the code. **A GET never spends a link**, because mail scanners fetch links first: `GET /api/v1/auth/verify/{token}` survives only as a redirect to the page
- `POST /api/v1/auth/magic-link/verify` — finishing a magic-link sign-in by **code**: the link's page shows six digits when it opens somewhere other than the browser that asked, for a client that cannot receive that link in its own session (a native app, a CLI, a second device), so the proof is typed rather than clicked. Same row, same 15 minutes, and same answers as the link's JSON branch — the session cookie, or `username_required` plus a signup token for an address with no account (docs/adr/013). Five wrong codes mark the row used, which burns the emailed link too: both prove the one thing, and a six-digit secret has to stop answering long before a guesser gets anywhere. Every failure is one indistinguishable `invalid or expired code`, so the endpoint cannot be asked whether an address was ever asked for here
- `PUT /api/v1/admin/users/{id}/email` — set a user's email address (docs/adr/072): the in-product repair for an account with no way back in, and for a typo'd address. Its own route rather than a field on `PATCH /api/v1/admin/users/{id}`, because pointing an account at a mailbox lets whoever holds that mailbox magic-link in — so it takes the step-up gate (docs/adr/017) that promotion takes. Normalized through `auth.NormalizeEmail` (sign-in is an exact `WHERE email = ?` match), refuses an address another account holds, audited as `admin.user_email_set`, and announced to the old address as well as the new one
- `GET /api/v1/admin/users/by-username/{username}` — one account as the admin screens read it (docs/adr/2026-12-03-an-account-is-administered-on-its-profile.md). **Admin → Users is a directory; an account is administered on its profile**, in `UserAdminCard`, and this is the card's read. It is a second request beside `GET /api/v1/users/{username}`, never fields on it: the public profile carries no email, role or trust and must not start to. It answers for a suspended account, which the public read 404s for every viewer, so the profile page still opens for an instance admin and the suspension can be lifted where it was made. A tombstone and `_system` are a 404 here and absent from `GET /api/v1/admin/users`
- `moved_to` on `PATCH /api/v1/nodes/{slug}` (patch admins) and on `PATCH /api/v1/auth/me` (the person themselves) — the "we've moved" pointer (docs/adr/090), ADR 012's third egress affordance. Nullable, `""` clears it, read back on `GET /api/v1/nodes/{slug}`, `/nodes`, `/nodes/tree` and `GET /api/v1/users/{username}`. http(s) only and never this instance's own domain, checked at every write path exactly as `event_url` is, because it renders as an href. A patch carrying one declines joins, follows and outsiders' event submissions with the pointer in the error body while its own members keep every act they had, and its actor document gains `movedTo` (no `Move` activity is emitted)
- `short_domain` on `GET /api/v1/instance`, and `website` / `links` on every patch write — **a short domain is a way in** (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md). `instance.short_domain` in patchwork.yaml names a second domain whose only job is `short.example/the-selvage` → `/patches/the-selvage`, a temporary redirect done by Caddy (`caddy.d/short-domain.caddy.example`). **Nothing is rendered on it and nothing should be**: cookies and passkeys belong to `instance.domain`, and a second surface is a second copy of every rule a patch page keeps. The patch page is the link page: website and links are buttons in About, in the order Patch Settings keeps (one PATCH of the whole list per change; at most 20 links, labels at most 60 characters). Website and links are http(s) only through `normalizeLinkURL` (`internal/handler/node_links.go`) at creation, the PATCH, a listing submission and the admin's unclaimed create; a bare address gains `https://`, a `links` value of the wrong shape is a 400, and old rows are filtered on read and again at the href by `httpHref` (`web/src/lib/links.js`). **A new place that renders a stored address as an href goes through `httpHref`.** A person's profile links take the same rule: `PATCH /api/v1/auth/me` runs them through `normalizeProfileLinks` before anything in the request is written, both reads drop old rows, and the profile page builds its hrefs with `httpHref`. They were stored and rendered as sent until 2026-12-07, which let a `javascript:` link run for whoever clicked it. Share (overflow menu and Patch Settings) offers the short link, or the page's own address without a short domain, and a QR code drawn in the browser. No per-link counts, by decision. **A patch can change its address** (docs/adr/2026-12-07-a-patch-can-change-its-address.md): `slug` on the same PATCH, admins only, audited `node.slug_changed`. Every address it gives up goes into `node_slug_history` and keeps leading to it for good: `middleware.RetiredSlugs`, directly in front of the router, rewrites `/api/v1/nodes/{old}`, `/api/v1/admin/nodes/{old}` and `/embed/patches/{old}` to the current slug and 302s `/patches/{old}/…`, and WebFinger resolves the old handle. So **a new `{slug}` route under one of those prefixes needs nothing for renames; one under a new prefix fails `TestEverySlugRouteFollowsARename` until the prefix joins `slugPathPrefixes`, and a slug read from anywhere other than a path needs `middleware.CurrentSlugFor`**. An old address is never given to a new patch, a username or another patch's rename; the patch may take it back; at most ten held
- `GET /api/v1/gazetteer/suggest?q=` — one **suggested placement** for an address (docs/adr/082). Authed and rate-limited. A miss and an instance with no gazetteer both answer `200 {"found": false}` — not 404, because a miss is the ordinary answer for a valid prose address and an error code would put a red console line under a form that is working. The confirm step is the point: the create form sends `latitude`/`longitude` only once somebody has confirmed a marker, so submitting the form never accepts a guess by silence
- `GET /api/v1/instance/icon` — the public quilt icon, rendered to SVG from the drafted design (docs/adr/043); an instance that has drafted none wears a starter block assigned from its name
- `home_patch` on `GET /api/v1/instance` and on `GET|PATCH /api/v1/admin/settings` — **a quilt can name one patch to start in** (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md). One instance setting holding a patch id, set by slug (`""` clears), empty by default; with it empty nothing changes. **A new account starts by following it** (`followHomePatch`, called from both signup doors; audited as `membership.follow` with `{"at":"signup"}`), and Welcome says so in one sentence. **A follow, never a membership**: auto-membership was asked for and set aside because quorum is counted against members, tile size follows member count, a membership is listed on a profile, and "tell members" would ring every account. Membership is the ordinary join on the patch's page; an empty My Quilt offers it too, for accounts older than the setting. **It stays an ordinary patch**: no type, no badge, no power, and `TestOnlyTheSettingsReadsConsultTheHomePatch` lists the only files that may name it. The one thing the quilt does with it is subtract: `tree.go` leaves its follows out of the shared-follower term, since every account has one. `homePatchReason` (`internal/handler/home_patch.go`) is the one rule for when it is offered: active, public, no `moved_to`, `open` or `approval_required`, and not hidden by the quilt's amended-lining policy. The public read is `null` otherwise and signup follows nothing; the write refuses such a patch with the reason, and the admin read states `offered` and `reason` for one that changed afterwards. The viewer's own standing for the empty-quilt offer is `homePatchOffer` in `web/src/lib/homePatch.js`, a pure function with real tests. Copy says the patch is for talking about the quilt, never that it runs it, and says "become a member", never "join". The setting stays behind in a seamrip with the rest of `instance_settings`
- `GET|PATCH /api/v1/admin/settings`, `POST /api/v1/admin/wipe` — quilt settings: rename/description overrides, the icon design (`icon_design`: a drafted block plus its fabrics; `null` clears it), danger-zone wipe (docs/adr/014, docs/adr/043)
- `GET|DELETE /api/v1/admin/usage`, plus `usage_stats` on the settings endpoint — **visitor counts** (docs/adr/2026-09-18-counting-visitors-without-watching-anyone.md). Off by default. On, a middleware around the SPA handler alone counts page loads per *route pattern* per UTC day and distinct visitors per UTC day, the latter as `sha256(salt ‖ ip ‖ ua)` under a random in-memory salt replaced at midnight and on restart; only daily totals (`usage_days`, `usage_visitors`) are ever written, pruned after 13 months, and both tables stay behind in a seamrip. **There is no script in the page and must not be**: the shipped privacy policy says there are no analytics scripts, and its `{usage_stats}` placeholder is rendered from the switch so the text is true in both states. Every clause of that "on" paragraph is a property of `internal/middleware/usage.go`; change one and change the other. The shipped Caddyfile keeps no access log, and the policy says that too
- `POST /api/v1/admin/attestation`, `GET /api/v1/instance/attestation-key` — proving the admin role to an outside party (docs/adr/087). The admin signs a verifier-supplied nonce; the blob is `base64url(payload).base64url(signature)`, RS256 over the *first segment's bytes*, signed with the instance service actor's key and good for 15 minutes. Instance-admin only and step-up gated (docs/adr/017), rate-limited, audited as `admin.attestation_issued` with the nonce. The statement names the domain, the claim and the times and **never a person** — no username, email or user id, because docs/adr/023's roster stays unpublished and a proof of the role must not become the roster by another route. The key endpoint is public, cacheable, and mounted **outside the federation gate** (unlike `/ap/instance`), so `EnsureInstanceActor` runs at startup regardless of `federation.enabled`. Verify with `patchwork -verify-attestation <blob>`, `internal/attest.Verify`, or the `openssl` recipe in docs/DEPLOYMENT.md — always against the key served at the domain you care about, never the one the blob names
- `GET|POST /api/v1/admin/native-apps`, `DELETE|PATCH /api/v1/admin/native-apps/{id}`, plus the two public files `GET /.well-known/apple-app-site-association` and `GET /.well-known/assetlinks.json` — the **native apps this quilt vouches for** (docs/adr/2026-09-20-an-instance-vouches-for-an-app.md). A phone hands a passkey to an app only if the domain publishes the app's identifier, so the identifiers are a table an instance admin fills in and the two files are rendered from it. **Empty by default and empty is a 404**: a quilt that has listed nothing publishes neither file, and the project hardcodes no app identifier anywhere. Adding is step-up gated (docs/adr/017), because publishing an identifier lets that app invoke the domain's passkeys — the same class of act as setting a user's email (docs/adr/072); removing is admin-only, since taking trust back is the safe direction. Audited `admin.native_app_add` / `admin.native_app_remove`. Both files are mounted **outside the federation gate**, like `/api/v1/instance/attestation-key`: an app store's fetcher has no account and does not care whether the instance federates. The Apple file carries `webcredentials` for every listed Apple app, and an `applinks` block only while an admin has turned on **open links** for at least one (docs/adr/2026-10-18-a-listed-app-may-open-the-quilts-links.md): `native_apps.open_links`, off by default, set by the PATCH (admin, no step-up, audited `admin.native_app_open_links`), refused for Android rows. The claimed paths are `appleLinkComponents` in `internal/handler/native_apps.go`, which mirrors the iOS client's routes; when a client learns a route, or the web adds one under a claimed prefix, change that list and `TestApplinksClaimMatchesTheClientsRoutes` together. An Android assertion arrives from `android:apk-key-hash:…` rather than the site's origin, so `auth.NativeAppOrigins` derives those origins from the listed fingerprints and `WebAuthnService.Reconfigure` reloads them at startup and after every add and remove — a listed app that signs in against a stale origin list fails at the last step of a ceremony that otherwise worked. The table stays behind in a seamrip (a fork answers at another domain and lists its own apps)
- `ai_use` (and `image_ai` where there is an image) on events, patches, proposals, notices and direct charter edits, plus `ai_work` on patches and `hide_ai_work` on `PATCH /api/v1/auth/me`: **a post says whether AI made it** (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). `none` | `assisted` | `generated`, NULL for unanswered, and only `generated` is ever shown. The instance switch `ai_disclosure` (`off` | `optional` | `required`, default optional) is on `GET /api/v1/instance` and the admin settings; in `required` a *create* without an answer is a 400 naming the field, while an edit that omits it keeps the stored one. Imported events (sources, CSV without the optional column) stay NULL and show provenance. A charter edit's answer is an `AI-Use:` commit trailer, not a column. `ai_work` is refused on an unclaimed patch and audited as `node.ai_work_set`; the per-person filter drops declared patches from the tree, `/nodes` and the events feed, never from My Quilt, and there is deliberately no instance-wide one. Report reason `unlabelled_ai`; actions `label`/`label_image` (instance queue) and `label` (a patch's notice queue) set the answer to `generated`
- `GET /api/v1/ai`, `PUT|DELETE /api/v1/admin/ai-page`: the AI page (docs/adr/2026-10-20-the-site-says-where-ai-is.md). The project part is `internal/handler/ai_defaults.go` and is not editable; the stewards' part is one setting. Its claims are held by tests that fail when the code moves: **a new way for the server to reach another machine** (any `safehttp`, `http.Client`, SMTP, dial or DNS call) fails `TestEveryOutboundCallerIsOnTheAIPage` until it is listed in `aiPageOutbound` with what it talks to; a model provider's SDK in `go.mod` or `web/package.json` fails `TestNoAIServiceDependency`; and its own words are held by SlopChop's copy-check like any other copy. It publishes no copy counts: it says AI helped, names what a person wrote, and points to `copy/REPORT.md` in the repository
- `update_check` on `GET|PATCH /api/v1/admin/settings`, `update` on `GET /api/v1/admin/overview`, and `instance.release_source` in patchwork.yaml: **the update notice** (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md). Off by default. On, the hourly sweep fetches the release source's `release.json` (docs/adr/085) once a day through `safehttp` (`internal/handler/update_check.go`), Overview states a newer version with its flags, and the instance admins get one `admin.update_available` bell per release (`CategoryAdmin`, normal priority for every release, so never emailed by default; a newer release deletes the unread one first). **It never updates anything, and the request says nothing about the instance**: two fixed headers, no query. `breaking` and `irreversible_migrations` stay three-valued, because ADR 085 says a missing flag is not false. Turning the switch on checks on that request; turning it off forgets the last answer. A `dev` build is never told a release is newer. Audited `admin.update_check_set`
- `GET /api/v1/whats-new`, `PUT|DELETE /api/v1/admin/whats-new`, `whats_new` on `GET /api/v1/instance`: **the What's new page** (same record). One Markdown document in one setting, written by the stewards, public at `/whats-new`, with one `ai_use` answer for the whole document. **Writing it tells nobody, by decision**: no notification, email, badge or record of who has read it, because docs/adr/076 keeps the bulletin the one broadcast, and `TestWhatsNewTellsNobody` fails if `whats_new.go` reaches for the notifier. Empty is absent: the GET is a 404 and the footer shows no link. The answer names no author (docs/adr/023). Audited `admin.whats_new_set` / `admin.whats_new_clear`. Both settings stay behind in a seamrip with the rest of `instance_settings`
- `GET /api/v1/legal/{privacy|terms}` — public legal documents: shipped defaults or admin overrides, rendered at /privacy and /terms; admin editing via `GET /api/v1/admin/legal` + `PUT|DELETE /api/v1/admin/legal/{doc}` (docs/adr/028)
- `PUT|DELETE /api/v1/nodes/{slug}/successor` — maintainer succession (docs/adr/051); `PUT` is step-up gated (`DELETE` clears the designation without step-up)
- `POST /api/v1/nodes/{slug}/seats`, `DELETE .../seats/{id}` — the council's chairs on an `elected` patch (docs/adr/100). A patch admin adds a vacant seat or removes an empty one; removing a **held** seat is refused, so the control can never unseat anybody. Either act is an entry on the governance Record and rings nobody's bell (docs/adr/2026-11-11-a-council-changing-size-is-recorded-not-announced.md); a term end moving still notifies. Adding a chair grants nobody anything — filling it is nomination (or a member standing for it, docs/adr/2026-11-11-a-member-can-stand-for-a-vacant-seat.md) plus ratification into that seat, inheriting *its* remaining term, never a fresh one — which is why the furniture is administrative and sitting in it is governed. **The role dropdown does not make an admin on an elected patch**; it names the vacancy to nominate into, or the date of the next contest. Refused off the `elected` model and where the venue is `elsewhere` (there the attestation supplies the council). A 403 rather than the noticeboard's 404: a council's seats are public, so the refusal hides the button, not the patch
- `POST /api/v1/proposals/{id}/candidates`, `PUT /api/v1/proposals/{id}/ballot` — elections: standing is a member act, the ballot is a PUT of the whole approved set (approval voting replaces wholesale)
- `GET|POST /api/v1/nodes/{slug}/attestations`, `PATCH /api/v1/nodes/{slug}/attestation-names/{id}`, `POST .../attestations/{id}/strike` — leadership decided elsewhere (docs/adr/052); read gated by `canReadGovernanceRecord` (default `nobody`), step-up write. A name is `seated` or `stood_down`, and only a seated name carries a role. **Strike, never delete** (docs/adr/2026-11-11-a-record-can-be-struck-through-and-names-who-stood-down.md): a record entered in error stays listed and crossed out, is never the record in force, and a correction it made stops correcting; striking the record in force re-applies the one now in force. "In force" is `attestationInForce`, so anything new that asks which record counts asks it there
- `GET|POST /api/v1/nodes/{slug}/amendment-attestations` — texts a meeting adopted (docs/adr/053); replaces the whole charter, checks no base
- `GET|POST /api/v1/nodes/{slug}/notices`, `GET|PATCH|DELETE /api/v1/notices/{id}`, `GET|POST .../{id}/replies`, `PATCH|DELETE /api/v1/replies/{id}` — the noticeboard (docs/adr/081). **Every route checks the room in the handler**: active admins and members of that patch, never followers, never an instance admin with no role there (a 404, not a 403 — the room's existence is not the caller's to learn). A notice rings the bell only with `tell_members: true` at creation; replies are flat and notify participants only. `GET|PATCH /api/v1/nodes/{slug}/reports` is the patch's own report queue for notices and replies (actions: `dismiss`, `remove`, `close_replies`); `POST /api/v1/reports` with `entity_type` notice/reply routes there and never to the instance panel
- `GET /api/v1/nodes/{slug}/moderation-log` — what a patch's admins did to keep order (docs/adr/2026-12-08-a-room-can-read-what-its-admins-did-to-keep-order.md), assembled from `audit_log` like the Record and stored nowhere. The noticeboard's room reads it (a 404 to anyone else, roleless instance admins included); removals and bans name the person and the admin, anything taken down names neither its author nor its text, and no report is ever shown. Paged, newest first, with `earliest_at`. **A new moderation act appears only if its audit row carries `node_id` and its action is in `moderationActions`**. An instance admin who acted while holding no admin role in the patch is listed as `by_instance_admin` with a null `actor` and never named (docs/adr/023); the capacity is the audit row's `acting_without_role`, written with the act, and older rows without it name whoever acted.
- `PUT|DELETE /api/v1/notices/{id}/pin` — **pinned notices** (docs/adr/2026-12-08-an-admin-can-pin-three-notices.md): patch admins only whatever `notice_posting` says, at most three (a fourth is 409), notifies nobody, audited `notice.pin` / `notice.unpin`. The pins lead `items` on the **first** page on top of `limit`, and `next_cursor` walks the unpinned notices only; `may_pin` is on the list and detail
- `POST /api/v1/notices/{id}/reactions`, `DELETE .../reactions/{emoji}`, and the same pair under `/api/v1/replies/{id}` — **reactions on the noticeboard** (docs/adr/2026-12-08-a-notice-and-a-reply-take-reactions.md): the comment emoji set (`allowedEmoji`, mirrored in `web/src/lib/reactions.js`), the room's 404 for everyone else, nobody notified, open while `replies_open` is off, blocked people's still counted. Each answers `{"reactions":[{emoji,count,me}]}`, and notices and replies carry the same list
- `POST /api/v1/reports` with `entity_type: "comment"` — **a proposal's comment can be reported, and a report nobody answers goes up a step** (docs/adr/2026-12-02-a-report-nobody-answers-goes-up-a-step.md). It exists for anyone who can read the proposal (`canReadGovernanceRecord`, not room membership: a member, a follower or a signed-in outsider on a public record; a closed record is a 404 to anyone outside the room) and the row carries the proposal's patch as `node_id`. **Patch queue** (`GET|PATCH /api/v1/nodes/{slug}/reports[/{id}]`, still patch-admin-only): a comment row has `entity_type: "comment"`, `target` = the comment's body, `proposal_id` (omitted for notices and replies) and `gone: true` once the comment no longer exists; actions are `dismiss` and `remove` (deletes the comment and, by cascade, its replies, audited as `comment.delete` with `proposal_id` and `report_id`, like `DeleteComment`); `close_replies` and `label` are a 400. The reporter hears "reviewed" as for a notice report. `comment.reported` rings the patch's admins (`CategoryProposals`, `AudienceAdminsOnly`, high; link = the patch's report queue; never names the reporter). **Escalation:** `content_reports.escalated_at` (nullable). `handler.SweepReports`, beside `SweepProposals` in the hourly loop, stamps a `comment` report still `pending` after 24 hours (`commentReportEscalationAfter`) and sends `admin.report_escalated` to instance admins once (`CategoryAdmin`, high, link `/admin/review/reports`); **notice and reply reports never escalate**. `GET /api/v1/admin/reports` then also lists rows with `entity_type = 'comment' AND escalated_at IS NOT NULL` (JSON gains `escalated_at`; `target_name` is an excerpt of the comment, `target_link` the proposal's page), and the admin overview's reports count mirrors it. `PATCH /api/v1/admin/reports/{id}` on such a row accepts only `dismiss` and `remove_content` (the action sets the status; anything else is a 400; a comment report not yet escalated is a 404; one already settled by the patch's admins is a 400 "already been reviewed"), and the patch's admins can still act on it: whoever acts first settles it. **A report with no room** (`node_id` NULL: node, event, user, proposal) now rings the stewards' bell with `admin.report` (`CategoryAdmin`, `AudienceSiteAdmins`, high, link `/admin/review/reports`, body = the reason, reporter never named; it reaches a steward who is also the reporter, like the other queue types) **What answers a report** (decisions 6 to 8): deleting a comment, by its author or an admin, resolves every pending report on it and on the replies its cascade takes (`settleReportsOnDeletedThread`, run before the DELETE), and the sweep resolves any whose comment is gone some other way before it escalates anything. A report about the viewing admin's own comment is theirs to neither read the reporter of nor answer: the queue sends `about_you: true` with `reporter_id`/`reporter_name` blanked, and both queues answer 403, so another admin or the step up settles it. Both queues claim a comment report with `UPDATE ... WHERE status = 'pending'` before acting and hand it back if the action fails. One open report per person per thing: a repeat answers 200 with the open report's id and rings nobody; past that, `ReportRateLimit` allows ten and one more every six minutes per account (429).
- `GET|PUT /api/v1/nodes/{slug}/notification-level`, `GET /api/v1/users/me/patch-notification-levels` — **a person's own notification setting for one patch** (issue #557), the third layer beside the patch's category config and the account-wide preferences. `level` is `everything` (the default, no row), `important` or `nothing`, set by anyone holding an active row in the patch, a follower included; anyone else gets a 404. **It only subtracts**: `quietedByPatchLevel` (`internal/notifications/patch_levels.go`) runs beside the block check in `Notify` and `NotifyCoalesced`, before any channel, so it covers the bell and email, and what it lets through still meets the other two layers. `important` keeps high-priority types and whatever `ringsThroughImportant` names; `nothing` keeps only `addressedToThePerson` (an answer to their own request or invitation, their removal or ban, a role or seat of theirs, an answer to something they submitted). **Adding a type to either list is a decision**, the way `blockSilenced` is; a vote owed is deliberately in neither. Instance-admin queues and the bulletin are never quieted by it, and `report.resolved` never passes through the `Notifier` at all. The list names only quieted patches the caller is still in; a row outlives leaving. No audit line. Erased on account deletion, in the personal export, travels in an admin seamrip and never in a member one
- `mentions` on every notice, notice reply and proposal comment, and "@username" in their bodies — **a mention rings one person who is already in the room** (docs/adr/2026-12-08-a-mention-rings-one-person-who-is-already-in-the-room.md). A write (`POST|PATCH` on notices, replies and comments) takes "@username" as typed; `planMentions` (`internal/handler/mentions.go`) resolves it only to an active admin or member of that patch, and, for an author outside the room (`viewerIsInPatchRoom`, the same line `GET .../members` draws before handing over the whole roster, passed in by the caller so `mentions.go` holds no instance-admin check of its own), only to somebody `GET /api/v1/nodes/{slug}/members` would list to them. Anything else, a follower, an outsider, `@everyone`, stays exactly as typed, writes no row and rings nobody, with no error to act as an oracle. **The stored body carries a slot token, `@{m:N}`, and a `mentions` row carries the person**; no read path may send a stored body raw. `renderMentions` substitutes the current username on the way out and returns the `mentions` array (`user_id`, `username`, `display_name`; always an array; `display_name` is the name the person goes by in that patch, read through `patchNameExpr`), so a deleted account reads "@Deleted account", a member a reader outside the room may not be shown reads "@Hidden member", and a token whose row did not travel reads "@Someone", none of them in the array. Where those three stand is sent as `unnamed_mentions` (`start`/`end` in code points of the body, always an array), which is how the page draws them as a muted chip with no link without matching words anybody could type; an entry is a place and never a person. None of the three labels is a possible username, and an edit that sends one back keeps the mention it stood for (`keptSubstitutes`), so an edit never drops a mention its author could not be shown. A handle or token inside a code span, a code block or a Markdown link is not a mention on the way in or out (`markdownProtected`). **A notification line for one of these bodies is `mentionExcerpt`, never `excerpt` of the typed text**, and one that can reach somebody outside the room (`proposal.comment`) carries the outsider's rendering. **Who an outsider is shown depends on the surface** (`mentionReader`): under a proposal on a public record (`commentReader`, which asks `proposalFederates`, so never a removal) a mention is named to every reader, signed out included, whatever `public_member_list` says, and only the member's own `visible` switch (docs/adr/006) or having left still reads "@Hidden member"; the proposal's composer carries a line saying the thread is public (`publicThread` on `CommentThread`), shown only there. Writing did not move: an outsider still mentions only who the members list would hand them, or a typed handle would answer whether somebody is a member. **A new read path for a notice, reply or comment body goes through `renderMentions`** (`quoteWithMentions` for a report queue). One ring per person per post (`notice.mention`, `proposal.mention`: specific-user, normal priority, in their surface's category), never the author, never again on an edit because a row is never removed by one, at most 20 people a post. Both types are in `blockSilenced` and in `ringsThroughImportant`, so a block drops them and the per-patch level keeps them at `important` and drops them at `nothing`. `Notifier.NotifyWithMentions` delivers the mentions first and leaves whoever they reached out of the thread's own notification (`notice.posted`, `notice.reply`, `proposal.comment`). The composer's autocomplete is the members list (`?search=`) and no other endpoint. No role mention, no event descriptions, never federated. `mentions` is kept on account deletion, listed in the personal export as `mentions_of_you` (place and time, never the text), travels in an admin seamrip, and in a member one only for comments in patches the exporter is inside
- `GET /api/v1/users/me/blocked`, `PUT|DELETE /api/v1/users/me/blocked/{userId}` — **blocking a person** (docs/adr/2026-12-02-a-block-is-the-readers-not-the-rooms.md). The list is `{"items":[{user_id, username, display_name, avatar_url, blocked_at}]}`, newest first, deliberately unpaged (one person's own list). PUT answers `{"status":"blocked"}`, DELETE `{"status":"unblocked"}`, both idempotent; blocking yourself is 400, an unknown or deleted account 404. **No audit-log line for either**, because instance admins read that log. A block changes the blocker's page only: notices, replies (`GET .../replies`) and proposal comments by someone the signed-in viewer has blocked come back with `hidden_by_block: true` and their text withheld (empty title/body/image; id, author, timestamps, `parent_id` and a comment's child replies stay; an anonymous reader and anyone who has not blocked the author get today's response, and a patch's report queue still quotes in full). `GET /api/v1/users/{username}` gains `blocked_by_viewer`, and comments carry `author_username`. `Notifier` drops `proposal.comment`, `notice.reply`, `notice.posted` and `membership.invited` for a recipient who blocked the actor, on every channel; every other type is delivered. A blocker's contact items are omitted from the members list and profile for the person they blocked. `blocked_people` is erased in both directions on account deletion, is in the personal export (own blocks only) and stays behind in a seamrip
- `POST /api/v1/label/message`, `GET /api/v1/admin/label/messages`, `PATCH /api/v1/admin/label/messages/{id}` — **the Label takes a message**, which is now the quilt's **feedback** at the SPA page `/feedback` and is not tied to the Label (docs/adr/2026-12-02-the-label-takes-a-message.md, amended by docs/adr/2026-12-09-feedback-belongs-to-the-quilt.md). The POST is open to anyone (`AuthOptional` reads a signed-in caller's account, never requires one), wrapped in `middleware.LabelMessageRateLimit` (its own limiter: 5 an hour per `ClientIP`, burst 3, and 60 an hour instance-wide; the limiter lives in the route, so handler tests call the handler directly and never meet it). Body `{topic, body, reply_to, page, client, website}`; `topic` is `person_or_post`, `account`, `broken` or `other`; `body` trimmed, 1-4000 characters; `reply_to` only from a signed-out sender and must look like an address, else it is ignored and stored empty; `page` and `client` are kept (cut to 300) only for `broken`, and `quilt_version` is the server's own `Version`, never the request's; a non-empty `website` is the honeypot and is answered 201 with nothing stored or rung; accepted whether or not a Label is published (it was a 404 without one); success is `201 {"ok":true}` with no id. It rings the instance admins with `admin.label_message` (`CategoryAdmin`, `AudienceSiteAdmins`, high, self-notifying; body is the topic in words, link `/admin/review/reports?tab=messages`; never the text, sender or address). High priority means the email channel is on by default, so where SMTP is configured an admin is mailed that same bell and nothing else is built. Admin list: `?status=pending|handled|dismissed|all` (default pending) and `?topic=`, newest first, `{messages:[...]}` with `sender` null for a signed-out message or a gone account. `PATCH` takes `{action: handled|dismiss}`: 404 unknown id, 400 other action, 400 "this message has already been answered"; a `handled` message from a signed-in sender sends them `report.resolved` "Message read", or, with an optional `reply` (at most 4000 characters), `label.reply` carrying it instead (high priority, so it can be emailed; refused with dismiss, for a signed-out sender or a deleted account; stored in `label_messages.reply`; docs/adr/2026-12-08-a-message-gets-one-answer.md), and a dismissed one tells nobody; audited `label_message.handled` / `label_message.dismiss` with id, topic and `replied` only, never the text. The admin overview's `reports` count includes pending messages. `label_messages` is kept on account deletion (the sender id is the tombstone's), is in the personal export as `label_messages_sent` (the sender's own: topic, body, status, created_at) and stays behind in a seamrip
- `GET /api/v1/nodes/{slug}/governance/rules` — **sends the whole rule set, and must.** The editor builds its submission by spreading what it loaded, so a field this drops is a field the next unrelated rules edit resets to its default

## Multi-Quilt / Cross-Quilt Following (docs/adr/024)

**Objects blend, places don't.** Another quilt as a *place* is always
visited at its own address: every switcher entry for another quilt is a
doorway (new tab, their site) — no surface ever renders another quilt's
whole view inside this one's URL. What blends in-app is *objects*: **My
Quilt** merges relationships — patches you follow on other quilts render
grouped by source quilt in **sashing**-framed regions (each quilt's own
branding color), alongside a merged event feed and map markers with source
chips — and a single remote patch renders as a read-only **remote patch
card** at `/quilts/{host}/patches/{slug}` (reached from My Quilt tiles,
notifications, and pasted patch links — the discovery search and
Connected Quilts settings recognize a pasted `https://host/patches/slug`
URL; this is the follow path, since browsing happens on their soil where
Follow can't exist).

- **Two connection tiers:** instance admins curate public **neighbor
  quilts** (`neighbor_quilts` table, admin panel → Settings → Neighbors, exposed on
  `GET /api/v1/instance` for every visitor, anonymous included); signed-in
  users add personal **connected quilts** (`user_quilts`,
  `/api/v1/users/me/quilts`, Settings → Connected Quilts).
- **Remote follows** live on the follower's home instance
  (`remote_follows`, `/api/v1/users/me/remote-follows`) with a display
  snapshot so tiles render even when the remote quilt is unreachable.
  Never auto-deleted — deletion and going-private are indistinguishable
  from outside. When federation is enabled on both ends, the **instance
  service actor** (an Application actor, `/ap/instance`) relays ONE AP
  Follow per remote patch — never the person's own actor, so nobody is
  enumerable in a remote followers collection. Event creation broadcasts
  `Create` to AP followers; the instance inbox turns inbound `Create`
  into `remote.event` notifications.
- **Doorways:** a quilt with `multi_quilt: false` declines cross-quilt
  *reads* (blending); it can still be neighbored/connected — its My Quilt
  region renders from snapshots and its patches' cards fall back to pure
  doorways. Never proxied around. On any remote patch card, joining/RSVPs
  are doorways to the remote site.
- **Registry-driven:** SPA accepts `?registry=<url>` — a session-only
  overlay on the switcher, never persisted (a discovery flyer).
- **CORS:** public GET endpoints return `Access-Control-Allow-Origin: *`
  when `multi_quilt: true`. Mutations are never cross-origin (the follow
  mutation posts to the person's home instance).

**Cross-quilt browsing is public-only.** Private nodes don't appear.

Registry JSON format:
```json
{
  "name": "Lancaster Community",
  "quilts": [
    { "url": "https://arts.lancaster.example", "tags": ["arts"] },
    { "url": "https://discgolf.lancaster.example", "tags": ["sports"] }
  ]
}
```

## ActivityPub (implemented)

Federation is live at the protocol level: actor documents, outboxes,
followers collections, WebFinger (`/.well-known/webfinger`), an inbox that
handles `Follow`/`Undo(Follow)`, HTTP-signature signing on outbound
deliveries and verification on inbound ones (with a required signed-header
set, a Date-skew replay window, and remote key caching), and a retrying delivery worker — all in
`internal/ap` and mounted in `cmd/patchwork/main.go`. Keypairs and `ap_id`s
are backfilled on startup, and stale-domain `ap_id`s are healed to the
configured domain. `federation.enabled` in patchwork.yaml gates the AP,
WebFinger, and governance git-transport mounts plus the delivery worker.
Live Mastodon interop (webfinger resolve, signed Follow/Accept both ways)
was verified 2026-07-13.

## Data Export / Seamrip

- `make export` — exports instance data to `./export/` as JSON files
- `make import IN=./export/` — imports into a fresh database with new UUIDs
- `GET /api/v1/admin/export` — admin endpoint returning a zip download

The seamrip mechanism is a governance safety valve: if a community's leadership goes sideways, members can fork the data to a new instance. The portability boundary (what travels, what stays) is defined once in `internal/seamrip` and documented in docs/adr/002 — memberships travel, so the fork keeps its inferred threads; keys, sessions, and AP identity do not.

**The boundary has two axes** (docs/adr/089). The first says what travels; the second says, for each travelling table, which rows a given *member* may carry out, and it is what `GET /api/v1/users/me/seamrip` runs. A member seamrip is the admin export's own queries wrapped in a viewer-scoped filter, not a second implementation — the failure mode ADR 002 exists to document is copies of the boundary drifting apart. `TestEveryTableHasAMemberViewRule` fails the build when a travelling table states no member-view rule.

**Adding a table means deciding whether it travels.** `TestEveryTableHasABoundaryDecision` requires every table in the schema to be either in `Tables()` or in an explicit stays-behind list with a reason — a new table fails the build until someone chooses. This exists because migration 050's `seats` silently didn't travel, and since election dueness is derived from `seats.term_ends_at`, a forked elected patch stopped holding elections forever.

**Governance repos don't travel, so they get rebuilt** (docs/adr/084). Rows without repos — a seamrip import, or a restore from the SQLite file alone — read fine and can never be *written*, because every governance write starts at `openBare`. `governance.Repair` reconciles the derived repos with the canonical `governance_docs` rows: create-missing on every boot (strictly create-missing, never a write into a repo that exists), and `patchwork -repair-governance` for the whole reconciliation with a per-patch summary, server stopped. It is a flag on the server binary rather than a `cmd/repair` because the distroless image ships only `/patchwork`. Synthetic commits are authored `Patchwork repair` and labelled in the charter history view — a rebuilt history must never pass for a real one.

**A repo has no seam, so its door carries the whole rule** (docs/adr/110, docs/adr/116). The git smart-HTTP transport hands over the entire bare repository — every doc body, its revision history, its diffs, and the editors' names in the commit metadata — so it is gated on `viewerIsInPatchRoom` (excluding followers even when `follower_permissions.charters` is enabled) and never on per-document visibility: there is no half-clone. `DirectEdit` mirrors members-only docs in regardless of visibility, so anything that opens one of these repos to a caller is opening all of it. The refusal and the not-found are deliberately one 404.

## Cutting a release

A `v*` tag publishes an image only if `release-notes/vX.Y.Z.md` is already on
main (docs/adr/085). Front matter carries `breaking`, `irreversible_migrations`,
`client_breaking` and a one-line `summary`; the body becomes the GitHub release notes and CI
attaches a `release.json` an unattended updater gates on. Write the file, run
`make release-notes-check TAG=vX.Y.Z`, *then* push the tag — the CI gate is on
the `image` job, so forgetting means no image at all, and the repair is a
commit plus moving the tag. Only a person can say a release is breaking; when
it is arguable, say `true`. From v0.36.0 the body also needs a `## For client
developers` section listing every change to what `/api/v1` accepts or
returns, or saying there is none, and `client_breaking` says whether a client
built against the previous release can be refused or misread — including
behind a new setting an admin can turn on
(docs/adr/2026-11-11-a-release-says-what-it-means-for-clients.md). Write the
section from the merged PRs as you go, not from memory at tag time.

## Key Principles

- Single-process. No Redis, no queues, no workers.
- No external service dependencies. Runs fully self-contained.
- Config over code. Community customization via patchwork.yaml.
- Antifascist by design. Default lining includes anti-discrimination baseline.
- The Go binary must run on a Raspberry Pi 4 with 2GB RAM.
- Distroless Docker image. Non-root container. SQLite file perms 600.
- Governance mirrors open source: the contributor ladder (follower → member → admin) is a core pattern.

## Design Rationale

### Why flat patches (no hierarchy)

The original model had "container" nodes (patches) with "leaf" children (stitches). In practice, community organizers don't think in nested hierarchies. A band and a venue are equally valid community entities — one shouldn't be subordinate to the other. Flat patches are honest about how real communities organize: as a network of peers, not a tree.

### Why inferred connections (no explicit edges)

Nobody will manually create a "thread" between two patches — that's admin busywork. But if 8 people are members of both Gallery Row and The Selvage, that IS a real connection, and it happened organically. The quilt visualization places patches with strong member overlap closer together, so spatial proximity communicates connection without needing a separate graph view.

### Why follower role (replacing moderator)

The admin/member/follower model maps directly to proven open source governance: maintainer/contributor/user. A band has 200 followers (fans) and 3 admins (bandmates). A venue has 500 followers and 15 active members. The moderator role was just an admin with fewer permissions — not a distinct relationship. Follower is a distinct relationship: interested observer with no voting rights but notification access.

### Why succession follows the leadership model

A patch's charter already tells members how admins are made — the three `leadership_model` values each promise a different mechanic. Before docs/adr/051 all three promised and none delivered. One universal mechanic was considered and rejected: an annual meeting suits a co-op and not a band, and picking one would have made two of the three descriptions lies. The first draft invented ad-hoc election-calling with an anti-griefing nomination filter; it was thrown out as over-clever. Small community governance is a solved problem — calendared elections, holdover, and a designated successor are the boring answers, and they are the ones shipped.

### Why governance is a spectrum, not a type

Instead of labeling patches as "community" vs "collective", the governance features (proposals, governance docs) are available to all but optional. A band just doesn't use them. This is driven by the existing membership_policy and whether governance docs/proposals exist — no new type field needed.
