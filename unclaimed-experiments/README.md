# Unclaimed cue: before and after (GitHub issue 574)

**Remove this directory before merge.** It exists so the change can be judged
from screenshots; nothing in the app reads it.

Taken from the seeded dev database (37 patches, 8 unclaimed), signed out, at
390x844 and 1440x900, light and dark. `out` is the whole quilt, `in` is zoomed
on the cluster of unclaimed tiles, `list` is the patch cards.

| | before | after |
|---|---|---|
| desktop, light, zoomed in | ![](before-desktop-light-in.jpg) | ![](after-desktop-light-in.jpg) |
| desktop, dark, zoomed in | ![](before-desktop-dark-in.jpg) | ![](after-desktop-dark-in.jpg) |
| desktop, light, zoomed out | ![](before-desktop-light-out.jpg) | ![](after-desktop-light-out.jpg) |
| desktop, dark, zoomed out | ![](before-desktop-dark-out.jpg) | ![](after-desktop-dark-out.jpg) |
| phone, light, zoomed in | ![](before-phone-light-in.jpg) | ![](after-phone-light-in.jpg) |
| phone, dark, zoomed in | ![](before-phone-dark-in.jpg) | ![](after-phone-dark-in.jpg) |
| phone, light, zoomed out | ![](before-phone-light-out.jpg) | ![](after-phone-light-out.jpg) |
| phone, dark, zoomed out | ![](before-phone-dark-out.jpg) | ![](after-phone-dark-out.jpg) |
| phone, light, list | ![](before-phone-light-list.jpg) | ![](after-phone-light-list.jpg) |
| phone, dark, list | ![](before-phone-dark-list.jpg) | ![](after-phone-dark-list.jpg) |
| desktop, light, list | ![](before-desktop-light-list.jpg) | ![](after-desktop-light-list.jpg) |
| desktop, dark, list | ![](before-desktop-dark-list.jpg) | ![](after-desktop-dark-list.jpg) |

## What changed

- The broken chain link is gone from quilt tiles and from list cards, with
  the code that drew it.
- On the quilt, an unclaimed patch's name badge has a dashed outline where a
  held patch's has a hairline. Same width, so badge measurement and collision
  are untouched; drawn on the badge's own vellum in the theme's muted ink, so
  it does not depend on the fabric underneath. No per-tile layer was added.
- On the list, a card carries the word: an "Unclaimed" chip on the card's
  image, top left. (The first pass put a dashed outline round the card's name;
  the owner asked for a chip instead.)
- The badge also says " (Unclaimed)" to a screen reader. The hover tip, the
  popup and the patch page still say "Unclaimed" as before.

## What an unclaimed tile looks like with no badge showing

Like any other tile: fabric and its motif, nothing else. Zoomed all the way
out, most small tiles have no badge, and unclaimed patches are usually the
small ones (they have followers but no members or events to grow on). In the
zoomed-out shots above none of the eight unclaimed tiles shows a badge, so at
that zoom the quilt no longer says which patches are unclaimed. Tapping one
opens the popup, which says it in words.

## Is the dashed badge enough?

For telling claimed from unclaimed among the names you can read: yes. Zoomed
in, the cluster of dashed badges on the right is clearly different from the
solid ones, in both themes, and six in a row stay quiet.

As the only cue on the quilt: partly. It is weaker than it looks in a mockup,
for two reasons seen in the running app.

1. It is absent exactly where the old mark was most present: far zoom and
   small tiles. That is a real loss of information, and arguably the right
   one, since the complaint was that the mark was everywhere and explained
   nothing.
2. The quilt's own seams are drawn as stitches, so a dashed line is already
   the most common line on screen. The dashes on a badge read as "different",
   but a first-time reader has no more reason to read them as "unclaimed" than
   they had for the chain link. The meaning still arrives through words: the
   hover tip on desktop, the popup on a phone.

The list chip does not have either problem, because it is the word.
