# The quilt draws lean

Date: 2026-12-11. Status: **accepted**; implemented. Amends docs/adr/066
and docs/adr/2026-12-09-tiles-stand-a-small-gap-apart.md: the shared
lattice, the warped blocks, the gap, the weave, the seam ink and the
chunking stand. The bevel, the raking light, the fold image and the wobble
along each edge are no longer drawn by default.

## Context

Panning and zooming the Lancaster quilt stuttered on a phone at 122
patches. WebKit repaints the whole quilt on every frame of a gesture
(Chrome does not), so every painted layer is paid for per frame.

Measured in WebKit at phone size, slowed until differences showed:

- The largest single cost of a frame was the clip that kept the bevel and
  the raking light off the tile gap, added with the gap two days earlier.
  It cost more than the strokes it clipped.
- The weave was the largest cost of a pan. It already stood down for a
  zoom.
- Fabric pieces, seam ink, topstitch, corner marks and labels were within
  noise.

The quilt was then served ten times over (1,220 patches) to see how it
grows:

- Loading blocked the page for about nine seconds, twice. The placement
  pass re-added every waiting patch's affinity to every placed patch on
  every step, which is cubic in the patch count, and the patch list and the
  canvas each ran it.
- Safari turned magenta on interaction, which is what WebKit paints when
  it cannot allocate a surface.
- Following the wobble between corners made the path data seven times
  larger (25 MB against 3.7 MB) for a difference that is hard to see at
  the opening view.

## Decision

1. **The quilt draws without the bevel, the raking light, the fold image
   and the wobble between corners.** Corners still sit where the lattice
   puts them, so a tile is still slightly off-square. The weave stays.
2. **The weave stands down for a pan** as it does for a zoom, and fades
   back when the gesture ends.
3. **Each cut comes back with a `?quiltx=` flag** (`shade`, `inshade`,
   `folds`, `wobble`, `weavepan`, or `full` for all of them), listed in
   `web/src/lib/quiltGap.js`. `inshade` draws the shading along lines
   stepped in from each tile's edge, which needs no clip.
4. **The placement keeps a running affinity total** per waiting patch,
   added to in placement order, so it sews exactly the quilt the recount
   did. At 1,220 patches it takes 0.2 seconds.
5. **The last layout is kept and reused** when the same patches and links
   are asked about again, so a load sews once. The key ignores the order
   of the links, which the server does not fix and the placement does not
   read.

## Consequences

- The look is flatter. The owner chose this, keeping the weave.
- The code for the removed effects is still there behind the flags.
  Deleting it is a later decision.
- The frame-time numbers are from a slowed desktop WebKit and a
  ten-times quilt on a laptop, not from a phone.
