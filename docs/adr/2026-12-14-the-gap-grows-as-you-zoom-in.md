# The gap grows as you zoom in, and a re-cut fades in

Date: 2026-12-14. Status: **accepted**; implemented. Amends
docs/adr/2026-12-09-tiles-stand-a-small-gap-apart.md, decisions 1 and 3:
the gap is still cut from the shared lattice, still held in screen pixels
by re-cutting at a power-of-two tier, and still 5 px where the quilt
opens. What changes is its width close up and how a re-cut is shown.

## Context

Two things the owner noticed zooming the quilt once the gap shipped:

1. **The re-cut snaps.** Inside a tier the gap drifts between about 0.7
   and 1.4 times its width. When the scale crosses into the next tier, the
   fabric is re-cut 180 ms after the zoom stops, and every tile's edge
   moves in one frame. It reads as the quilt jumping just after it came
   to rest.
2. **Close up, the gap disappears.** Five pixels between tiles that are
   80 px across is a gap; between tiles 400 px across it is a hairline,
   and the quilt goes back to reading as one slab.

A throwaway prototype compared four ways to settle a re-cut (snap, a
cross-fade, tiles easing to size with the shading waiting, and with the
shading in place) and a slider for a gap that grows with zoom. The owner
chose the fade ("fade is totally fine") and asked for a gap that is "this
size when you're zoomed further out, but a little more pixels when
you're zoomed in". The prototype opened at the square root of the zoom
past 1x: 5 px at 1x, 7.1 at 2x, 10 at 4x, 12.2 at 6x.

## Decision

**1. The gap grows as the square root of a lattice cell's size on
screen, past 90 px.** A cell of 90 screen pixels or less keeps 5 px,
which covers every opening view: a desktop opens near 1x over a cell of
up to 80 units, a phone near 2x over a cell of about 30. Past that, the
gap is 5 px times the square root of how far past 90 px the cell is, so
it is about 10 px when a cell is 360 px across. It is measured on the
cell and not on the zoom because a phone's opening zoom is about twice a
desktop's, and both should open at the gap the owner chose. It is still
cut for the tier, not the exact scale, so a zoom inside a tier is still
a transform and nothing is rebuilt per frame. `GAP_GROW_FROM_PX` and
`GAP_GROW_EXP` in `web/src/lib/quiltGap.js` are the two numbers.

**2. A re-cut is cross-faded.** Before the fabric is re-cut, the quilt as
it stood is cloned over itself; the real quilt is rebuilt underneath and
the copy fades out over 220 ms, the same time the weave takes to come
back. The copy carries no ids, takes no pointer events and is hidden
from assistive technology. A second re-cut during a fade removes the
first copy. With reduced motion there is no copy and the re-cut shows
in one frame, as before. Only the tier re-cut fades: a relayout or a
filter rebuilds the cloth the way it did.

The tiles easing to their new size was looked at and not chosen. It
needs the inset animated per frame, which is a re-cut per frame, and
that is the cost the tier exists to avoid.

## What it costs

For 220 ms after a re-cut, the quilt is in the page twice, and the copy
is composited at a changing opacity. The re-cut already costs one long
frame (100 to 350 ms at 300 to 780 patches in the earlier measurement);
the clone is taken in the same task. The fade lands after the gesture
has stopped, when the frames are not being used.

## Not adopted

Both stay behind `?quiltx=` for comparison:

- `flatgap` holds the gap at 5 px at every zoom, as it was.
- Re-cutting at every √2 instead of every 2 would halve the drift and
  so the change a fade has to cover, at twice the re-cuts. Not built.
