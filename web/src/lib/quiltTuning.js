// Numbers the quilt canvas draws by, moved out of QuiltCanvas.svelte: badge
// thresholds, the zoom extent, the cloth's edge steps. Constants only.
import { CLOTH } from './quiltCloth.js';
import { QX } from './quiltGap.js';

// On-screen tile size at which a tile earns a label, and the smaller one at
// which it finally gives that label back (see updateLabels).
//
// Two thresholds rather than one because a single one is a line that gets
// crossed twice: a zoom-out is a stream of passes, the tile shrinks past 52
// in the middle of it, and any wobble — a pinch that gives a pixel back, a
// rebuild that re-rounds the tile — flips the name on and off.
//
// The band is narrow on purpose. A pill is already wider than a 52px tile,
// so every pixel of hold past that is a name floating further from the tile
// it belongs to: at 38 the seeded quilt kept names hovering over a thumbnail
// long after the tiles under them had stopped reading as tiles. 44 is about
// 15% — enough to swallow the wobble a gesture produces, not enough to hold
// a name into a zoom with nothing to attach it to.
//
// 48 was tried, to clear the last few names from the far zoom-out, and
// reverted. It does not clear them: at k≈0.58 and k≈0.54 the same three
// names still sit over the thumbnail — and they sit there in a build with no
// hysteresis at all, because a pill has always been wider than a tile at
// that size. 48 only moves the boundary one notch, to k≈0.49, and the sweep
// prices that notch at three badges lost at k≈1.6, a zoom people browse at.
// A narrow notch for a narrow notch, and the wrong one. If the far zoom-out
// ever needs fixing for real, the lever is not here: either drop every badge
// below an absolute zoom, or scale the pill down so it stops outgrowing its
// tile.
//
// This band is NOT what stops a badge blinking off and back on mid-zoom;
// that is a collision, and LABEL_KEEP_GAP is what settles it — see there
// for how completely it settles it at the value shipped. Over a 34-step
// sweep of the seeded quilt this threshold alone changed no reappearance at
// any value from 52 (no hysteresis) down to 30.
export const LABEL_MIN_PX = 52;
export const LABEL_KEEP_PX = 44;
// A name badge's TEXT is its name's alone (CONTEXT.md "Name badge"); how
// that text is broken across lines is the tile's, and the two constants
// below bound the choice rather than making it. See updateLabels.
//
// The cap is deliberately narrow and the line budget deliberately deep.
// Two adjacent tiles both earn a badge only when the tile pitch clears
// `widest pill + LABEL_GAP`, so the WIDEST name governs how far in one
// has to zoom before a row stops alternating label/no-label. Tiles are
// square and a pill is wide and short, so wrapping spends the dimension
// that has room: across the Lancaster instance's names, 110/3 lines puts
// the widest pill at 126px against 158px for the old 140/2.
//
// The two move together or not at all. Lowering the cap alone does not
// narrow the longest names — their balanced two-line split is already at
// the ceiling — it ellipsises them. At 110/2 ten of 44 names clip; at
// 110/3 none do, including one ("Long's Park Amphitheater Foundation")
// that was already clipping at 140/2.
// The width cap, as a multiple of the badge's own font size rather than a
// pixel count: 8.5em is the 110px that was measured against the old 13px
// type, and stated this way it follows --pw-label-font wherever that lands
// instead of quietly becoming a different cap at a different size.
export const LABEL_TEXT_EM = 8.5;
export const LABEL_MAX_LINES = 3;
// Minimum visible quilt between placed badges; a rival badge that can't
// clear this gap stays hidden until a closer zoom, and a badge already on
// screen holds its place down to LABEL_KEEP_GAP. Sized by eye against a
// dense quilt: a name-only pill is ~65px narrower than the old motif-and-
// role one, so at the pre-corner-mark gap of 12 many more badges cleared
// collision and the quilt went back to being papered in them.
//
// Left at 32 when the cap above came down, having been measured rather
// than assumed: against the narrowed pills, dropping this to 20 bought
// exactly one more badge across the crowded zooms (25 against 24 at the
// densest) and spent every pixel of breathing room to do it. The cap is
// the lever here; this is not.
export const LABEL_GAP = 32;
// What an incumbent owes instead — the collision half of the hysteresis
// above, and the half that does the work. Badges drift together as the quilt
// scales, and on one gap a badge that crosses 32px of separation is dropped,
// then re-placed a step later when its rival is dropped or reshaped: the
// blink both KEEP constants exist to stop.
//
// This is the most an incumbent is ever forgiven, reached only on a roomy
// tile (LABEL_ROOMY_PX below); a badge nearer the size floor owes more.
//
// 26 is a deliberate trade, and it is not the value that stops every blink.
// Measured over the same 34-step sweep: 32/32 left three names blinking out
// and back, 32/26 two, 32/18 none, at 394 and 422 badges-on-screen
// respectively. What the six extra pixels buy is breathing room — LABEL_GAP
// above is 32 because a quilt papered in pills stops reading as a quilt, and
// an incumbent allowed all the way down to 18 spends most of that. They also
// cost a little wrapping: at 26 a few names stack a line deeper than they
// need to, purely to clear the wider gap.
//
// Re-measured once the ramp below existed, since 18 won on flicker before
// it: under the ramp it no longer does. 18 raises reappearances from 2 to 3
// while adding twelve badges across the sweep. Whatever the flat gap needed
// a low floor for, the ramp does better.
export const LABEL_KEEP_GAP = 26;
// ...and only as far as its tile has room to justify. An incumbent on a
// 52px tile owes the full 32; one on an 80px tile or bigger owes 26; between
// those the gap slides. Without this the relaxation applies hardest exactly
// where it looks worst — zoomed far out, where every tile is near the floor,
// the whole quilt is a thumbnail and holding five names over it reads as
// clutter rather than continuity (desktop far zoom: 5 names against 3).
//
// A ramp and not a threshold, which was the first attempt: a gap that flips
// at a tile size is one more line to cross, and badges crossing it blink for
// exactly the reason the KEEP constants exist. Measured over the 34-step
// sweep, a hard cutoff at 78 or 95 took reappearances from 2 back up to 4,
// while the ramp holds at 2. Nothing about a tile's size should be a cliff.
export const LABEL_ROOMY_PX = 80;
// Below this container width the quilt is a phone-sized surface.
export const NARROW_VW = 700;
// How far the ideal tile size may drift from the one on screen before a
// resize earns a full relayout rather than a view adjustment (handleResize).
export const BASE_UNIT_DRIFT = 0.1;

// The zoom extent, which the fit is clamped to as well.
export const ZOOM_MIN = 0.3;
export const ZOOM_MAX = 6;
export const ZOOM_STEP = 1.5; // one press of the zoom buttons

// How finely an edge follows the wobble between its corners; `straight`
// (lib/quiltGap.js) takes one step. ?quiltx=inshade is inShadeLayers.
export const EDGE_STEPS = QX.straight ? 0 : CLOTH.quality;
export const BEVEL_LAYERS = [[3.2, 0.05], [1.9, 0.07], [1.0, 0.13]];
