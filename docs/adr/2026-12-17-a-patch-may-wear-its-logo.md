# A patch may wear its logo

Date: 2026-12-17. Status: **accepted as a trial**. Built to be looked at on
a running quilt; the open questions at the end are the maintainer's.

## Context

Brands and organisations on the quilt asked to show their logo on their
patch. Two records stood in the way, both on purpose. docs/adr/007 says
the instance stores references to media and never bytes, because the
binary has to run on a Raspberry Pi. docs/adr/029 says the block drafter
takes no image: "a brand that wants its logo drafts it out of seams like
everyone else".

A first build kept both records whole by laying the logo over the patch as
a separate layer: a plate on the patch page and a one-colour print on the
tile. The maintainer looked at it and asked for the other shape: the logo
belongs in the patch editor, as a piece of the block.

## Decision

**The logo is one square of a drafted block.** This amends docs/adr/029:
the drafter still takes no text and no free colour, and it now takes one
image, in one place.

- A drafted block may name one **logo square**: `block.logo` in
  `nodes.appearance`, `{col, row, span}`, a square of whole cells. It spans
  at most half the grid each way, so a logo is never more than a quarter of
  its block, and a 1×1 block has no room for one. A curated block has none.
- The square is placed with the drafter's **Logo** tool, in Patch Settings,
  and saved with the appearance like a seam or a colour.
- The picture is drawn in that square wherever the block is drawn: the
  quilt tile, the patch page's cover, cards and previews. The square turns
  with the block; the picture in it stays upright. It is drawn in its own
  colours, over whatever fabric the square has.
- A square with no approved logo draws nothing, and the fabric under it
  shows.

Because the cover is the block repeated, the logo repeats across it, and a
card that crops the block may crop the logo. That follows from the logo
being part of the block and is accepted for the trial.

**It is the one image whose bytes the instance keeps.** docs/adr/007 holds
for every other image. The exception is bounded:

- one logo a patch, in `node_logos`;
- a PNG at most 256 pixels square and 64 KB, never SVG;
- the browser resizes the file before it is sent, so the original never
  leaves the person's machine;
- the server checks the header before decoding a pixel, then decodes and
  encodes the image again, so nothing is stored as sent.

A thousand patches with a logo each is at most 64 MB, and the logos tried
so far stored at 8 to 16 KB.

**Who and when.** Only an active patch's own admins set or remove its
logo, never an instance admin with no role there. A new picture is
`pending` and is shown only to those admins until an instance admin
approves it at Admin → Review → Logos. Moving the square is an appearance
change and is not reviewed again. A decision names the version of the
picture it is about, so one replaced since the queue was read is not
approved or removed unseen. The queue lists pending logos only; taking an
approved one down has no screen yet. The table stays behind in a seamrip; the square travels with
the appearance and shows fabric on the fork.

## Consequences

- The quilt now carries pictures in their own colours, which docs/adr/029
  kept out so that it reads as one quilt. The quarter-block limit and the
  review are what hold that.
- The quilt's own icon (docs/adr/043) is drafted in the same drafter and
  takes no logo square.
- A remote patch drawn from a snapshot shows no logo: its address is on
  the other quilt.

## Open

- A way to take an approved logo down (a report action, or the queue
  listing approved ones), and a rate limit on uploads.
- Photographs: a busy picture does not fit in 64 KB at 256 pixels and is
  refused.

- Whether any claimed patch may add a logo, or only ones a steward marks.
- Review before publishing, as built, or publish and rely on reports.
- Whether a replaced logo keeps showing while its replacement waits.
- Whether the cover should show the logo once instead of repeating it.
