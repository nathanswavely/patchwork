/**
 * The quilt walkthrough (CONTEXT.md "Quilt walkthrough",
 * docs/adr/2026-12-20-the-quilt-gets-a-walkthrough-and-nothing-else-does.md):
 * what it remembers, and the two pieces of geometry its component needs.
 *
 * Shown once per browser, signed in or not, so the flag is one unscoped
 * key, as the intro card's is.
 */
const KEY = 'patchwork_quilt_walkthrough_seen';

export function isWalkthroughSeen() {
  try {
    return localStorage.getItem(KEY) === '1';
  } catch {
    return false;
  }
}

export function markWalkthroughSeen() {
  try {
    localStorage.setItem(KEY, '1');
  } catch {
    // Storage unavailable (private mode): it shows again next load.
  }
}

// Asking to see it again is a count and not a flag, so asking twice in a
// row is still two asks.
let replays = $state(0);
export function replayWalkthrough() { replays += 1; }
export function getWalkthroughReplays() { return replays; }

const inside = (r, box) =>
  r.left >= box.left && r.top >= box.top && r.right <= box.right && r.bottom <= box.bottom;

const gap = (a, b) => Math.max(
  0,
  Math.max(a.left, b.left) - Math.min(a.right, b.right),
  Math.max(a.top, b.top) - Math.min(a.bottom, b.bottom),
);

const area = (r) => (r.right - r.left) * (r.bottom - r.top);
const around = (a, b) => ({
  left: Math.min(a.left, b.left),
  top: Math.min(a.top, b.top),
  right: Math.max(a.right, b.right),
  bottom: Math.max(a.bottom, b.bottom),
});

/**
 * Which two patches to point at: of the tiles wholly inside `box`, the
 * touching pair that is biggest and wastes least, since the hole is one
 * rectangle around both and whatever else falls inside it is a third
 * patch in a picture of two. `first` is the bigger of them. Null when the
 * quilt cannot show two side by side, which is when there is nothing to
 * say about neighbours.
 */
export function pickTiles(rects, box) {
  const whole = rects.filter((r) => r.width >= 40 && r.height >= 40 && inside(r, box));
  let best = null;
  for (let i = 0; i < whole.length; i++) {
    for (let j = i + 1; j < whole.length; j++) {
      const a = whole[i];
      const b = whole[j];
      if (gap(a, b) > 16) continue;
      const pair = around(a, b);
      const both = area(a) + area(b);
      const score = both - 3 * (area(pair) - both);
      if (!best || score > best.score) best = { score, first: area(b) > area(a) ? b : a, pair };
    }
  }
  return best && { first: best.first, pair: best.pair };
}

/**
 * Where the card goes: under the hole if it fits, over it if that fits,
 * and otherwise at the foot of the screen. Always inside the viewport.
 */
export function placeCard(hole, card, view, margin = 12) {
  const left = Math.max(
    margin,
    Math.min((hole.left + hole.right) / 2 - card.width / 2, view.width - card.width - margin),
  );
  let top;
  if (hole.bottom + margin + card.height <= view.height - margin) {
    top = hole.bottom + margin;
  } else if (hole.top - margin - card.height >= margin) {
    top = hole.top - margin - card.height;
  } else {
    top = view.height - card.height - margin;
  }
  return { left, top: Math.max(margin, top) };
}
