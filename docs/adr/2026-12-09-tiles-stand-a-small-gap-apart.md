# Tiles stand a small gap apart

Date: 2026-12-09. Status: **accepted**; implemented (issue #581);
decisions 1 and 3 amended by
docs/adr/2026-12-14-the-gap-grows-as-you-zoom-in.md. Amends
docs/adr/066: its shared lattice, warped blocks, cloth layers, chunking
and zoom rule stand. What changes is its second decision (the seam as ink
on top of tiles that meet) and the binding.

## Context

A first-time reader on a phone could not find a patch they knew on the
quilt (issue #581). Their account: tiles pressed edge to edge give the
eye nowhere to rest, and "a couple of pixels between patches would let it
breathe".

ADR 066 closed the gap on purpose. The gap it closed was a bad one: each
tile cut its own inset from its own outline, so the space between two
neighbours was the sum of two unrelated numbers, pinching and flaring
along one boundary, and it was world geometry, so it was invisible
looking at the whole quilt and eleven pixels of grey slab reading one
patch. Those were faults of how the gap was made. The reader's complaint
is about there being none.

Several ways of putting one back were built behind a `?quiltx=` switch
and looked at on the same data, on a phone and on a desktop.

## Decision

**1. Tiles stand 5 screen pixels apart and the page shows through.** No
backing cloth, no sashing colour. Of the variants looked at this was the
plainest that answered the complaint.

**2. The gap is cut from the shared lattice, never painted over it.** A
tile's block was already stretched onto the lattice cells the tile
covers. It is now stretched onto an inset of that same field: the unit
square is squeezed into a rectangle a half-gap inside each side before
the lattice carries it to world space. Each tile's edge is therefore an
offset of the seam curve it shares with its neighbour. Two neighbours
read one curve and each steps back from it, so they cannot overlap and
the gap between them follows the wobble. This is what ADR 066 asked of a
boundary, kept: the gap belongs to the boundary and neither tile invents
its own.

The first attempt painted a page-coloured stroke along every seam. It
covered the edge of the fabric, blobbed where four tiles met and left the
bevel half hidden. It was thrown away.

**3. The gap is held in screen pixels by re-cutting at a zoom tier.** An
inset is world geometry and would grow with zoom, which is the fault ADR
066 recorded. The inset is cut for the nearest power of two of the
scale, and the fabric is re-cut only when the scale crosses into another
tier, after the gesture settles. Inside a tier the gap drifts between
about 0.7 and 1.4 times its width. This keeps ADR 066's eighth decision:
a zoom is a transform, and only a crossed tier is a rebuild. The quilt's
opening scale is worked out before the first cut, so a page load cuts
once.

**4. Each tile has an edge of its own.** No boundary is shared any more,
so the seam ink, the topstitch, the bevel and the doming run along each
tile's own outline, and nothing needs deduplicating. The bevel and the
doming are centred on that edge and half of each would fall on the page,
so those two layers are clipped to the fabric: one clip path each for the
whole quilt, the same shape the fold image already used. The light still
comes from one lamp. The **binding** is gone: every tile already ends at
an edge, and a heavier line around the outside of separate tiles
described a join that is no longer there.

**5. The hover scrim is held to the fabric**, so the gap beside a dimmed
tile stays clear.

## What it costs

The quilt is no longer watertight. ADR 066 measured zero background hits
between tiles and counted that as the point. It is now the opposite by
choice, and the page's own texture is what shows.

A re-cut repaints every visible tile. Measured in headless Chromium on a
quilt synthesized from the seed patches, through one zoom in and out and
a pan:

| Patches | Shared seam (before) | Gap |
|---|---|---|
| 37 | 16.7 ms median, 16.8 worst | 16.7 ms median, 16.8 worst |
| 300 | 16.7 ms median, 33 worst | 16.7 ms median; two re-cuts, 100 to 130 ms each |
| 780 | 16.7 ms median, 33 p95, 67 worst | 16.7 ms median, 50 p95; two re-cuts of 240 and 350 ms, worst frame 450 |

The median frame is unchanged, and the gap draws slightly fewer nodes
than the shared seam did, since the binding is gone. At 780 patches the
95th-percentile frame is slower (50 ms against 33). The re-cut is
one long frame per tier crossed, landing 180 ms after the zoom stops. Page
load showed no added long task at either size.
These are software-rendered numbers on synthetic data and have not been
taken on a phone.

## Considered and not adopted

All of these stay behind `?quiltx=` (`web/src/lib/quiltGap.js`) so they
can be looked at again; none is a decision.

- **A hairline (1.5 px) and a wide gap (9 px).** The hairline is hard to
  tell from the seam ink it replaces. The wide one starts to read as a
  grid of cards.
- **A gap that is world geometry** (`world`). It reaches about 55 px at
  full zoom, which is ADR 066's objection, seen again.
- **A dark or pale backing cloth** (`dark`, `sash`), cut to the true
  seams so the quilt is watertight again and reads as sashing. Pale is
  close to the page on the default theme. The owner chose the page.
- **Gap width by affinity** (`gapaff`): a hairline between strongly
  connected neighbours, wide where there is no link. It is the one
  variant where the gap says something, and it does make the connected
  core close up. Not chosen for now.
- **A category colour behind each tile** (`tagsash`). The hashed tag
  colours land too close together to separate neighbourhoods; it would
  need a palette chosen for the job.
- **A name inside each tile** (`names`), in place of the floating badges.
  Labels are their own question and are not settled here.

## Not answered here

Issue #581 also asks whether the quilt is meant to be a finding tool at
all, what labels do at 500 patches, and whether a tile may carry an
image. A gap answers none of those.
