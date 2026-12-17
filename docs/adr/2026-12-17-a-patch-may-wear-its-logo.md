# A patch may wear its logo

Date: 2026-12-17. Status: **accepted as a trial**. Built to be looked at on
a running quilt; the open questions at the end are the maintainer's.

## Context

Brands and organisations on the quilt asked to show their logo on their
patch. Two records stood in the way, both on purpose. docs/adr/007 says
the instance stores references to media and never bytes, because the
binary has to run on a Raspberry Pi. docs/adr/029 says the block drafter
takes no image: "a brand that wants its logo drafts it out of seams like
everyone else", so that the quilt keeps reading as one quilt.

A logo sewn into the block would also be drawn wherever the block is. The
patch page's cover is the block repeated like yardage under a scrim, and a
list card crops it, so the logo would appear four times, darkened, and cut
in half. That is the next complaint, not the answer to this one.

## Decision

**The logo is a layer over the patch, never part of its block.** The block
stays fabric and seams and docs/adr/029 stands as written. The logo is
drawn once per surface:

- on the patch page, in its own colours, on a white plate in the corner of
  the cover opposite Settings;
- on the quilt tile, as a **print**: the logo's shape in one colour, in the
  middle third of the tile. The colour is white, black, or one of the
  patch's own fabrics, so a tile still wears only the quilt's colours.

A print is not drawn where it would be under 20 pixels on screen; the tile
shows its motif alone. A tile's name badge is centred where the print is,
so on a tile wearing both the print moves up and the badge sits under it.

**The instance keeps these bytes, and only these.** docs/adr/007 holds for
every other image. A logo is the exception because a reference would hand
every visitor's address to whoever hosts it, on every page that draws the
quilt, and because the cost can be made small enough to stop mattering:

- one logo a patch, square, at most 256 pixels a side and 64 KB;
- the browser resizes the picked file to 256 square and encodes it as PNG,
  so the original never reaches the server; PNG, JPEG and WebP may be
  picked, never SVG, which can carry script;
- the server checks the header before decoding a pixel, decodes, and
  encodes again. What it stores and serves is only ever pixels it wrote
  itself: no metadata, no trailing bytes;
- the print mask is worked out once, at upload. It is the logo's own alpha
  where the logo has a clear background and whatever differs from its
  corners where it has not: a silhouette, so the result is predictable;
- a removed or replaced logo's bytes go with its row.

A flat logo is about 20 KB at that size and a busy one 50 to 60 KB, so five
hundred logos are 10 to 32 MB in the database file and in every backup of
it.

**Who may add one, and who sees it.** Only an active patch's own admins set
or remove its logo. An unclaimed patch has none: nobody runs it, so nobody
there can say what its logo is. An instance admin holding no role on a
patch is refused like any outsider.

A new logo is `pending` and is shown to that patch's admins and to nobody
else until an instance admin approves it, the way a suggested tag waits
(docs/adr/114). This departs from docs/adr/029's "drafts go live on save"
on purpose. A drafted block is geometry; a logo is a claim to be somebody,
and the first person to see another organisation's mark on a patch should
be a steward. Replacing the picture is a new review. Changing the print
colour is not.

An instance admin can remove a logo in any state. The patch is left alone
and wears its block and motif, as `reset_appearance` and `remove_image`
leave it.

**It stays behind in a seamrip.** The bytes were approved by this quilt's
stewards. A fork's patches upload theirs again.

## What this does not do

- No logo on list cards, on the map, in feeds, in the events embed or in
  ActivityPub. Each is a decision of its own.
- No report reason or report action for a logo yet. Removal is the queue's
  `remove`, by patch id.
- No notification when a logo is approved or declined. The settings page
  states which.
- No answer to "did AI make this" (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).

## Open questions

1. Whether the tile should wear a logo at all, or only the patch page.
2. Whether any active patch may have one, or only patches a steward marks.
3. Whether review comes first, as built, or logos publish and rely on
   reports.
4. Whether replacing an approved logo should keep the old one public until
   the new one is approved. As built, the patch has no public logo in
   between.
