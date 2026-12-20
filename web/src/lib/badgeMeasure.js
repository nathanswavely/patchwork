/**
 * How wide a patch's name badge must be (QuiltCanvas.svelte). Measured with
 * a canvas 2D context the caller owns and has set the font on.
 */

/**
 * Narrowest balanced width for `words` broken into exactly `lines` lines —
 * the width of the longest line under the best split, mirroring what CSS
 * `text-wrap: balance` will do inside the pill.
 *
 * Recursive with a memo rather than a scan of split points: at two lines
 * those are the same thing, but at three the choices interact, and taking
 * the greedy split first can strand a long tail word on its own line.
 */
export function balancedWidth(ctx, words, lines, from, memo) {
  if (lines === 1) return ctx.measureText(words.slice(from).join(' ')).width;
  // One slot per (start word, lines remaining); lines is small and bounded
  // by the caller's line cap, so the stride only has to clear it.
  const key = from * 8 + lines;
  const hit = memo.get(key);
  if (hit !== undefined) return hit;
  let best = Infinity;
  // Leave at least one word for each remaining line.
  for (let end = from + 1; end <= words.length - (lines - 1); end++) {
    const head = ctx.measureText(words.slice(from, end).join(' ')).width;
    // A line already wider than the best full answer can't be beaten by
    // whatever follows it — max() is monotone in this term.
    if (head >= best) break;
    best = Math.min(best, Math.max(head, balancedWidth(ctx, words, lines - 1, end, memo)));
  }
  memo.set(key, best);
  return best;
}

/**
 * Every shape one name can wear, shallowest first: {textW, lines} for each
 * line count that actually buys a narrower pill.
 */
export function measureShapes(ctx, name, textMax, maxLines) {
  const shapes = [];
  const full = ctx.measureText(name).width;
  if (full <= textMax) shapes.push({ textW: Math.ceil(full), lines: 1 });
  // Deeper splits, kept only while each one is still narrower than the last
  // — a line that buys no width is a line spent for nothing. +2px slack
  // absorbs canvas-vs-layout rounding.
  const words = name.split(/\s+/);
  let narrowest = full;
  for (let lines = 2; lines <= maxLines && words.length >= lines; lines++) {
    const best = balancedWidth(ctx, words, lines, 0, new Map());
    if (best >= narrowest) break;
    narrowest = best;
    if (best <= textMax) shapes.push({ textW: Math.ceil(best) + 2, lines });
  }
  if (shapes.length === 0) {
    // Nothing fits on word boundaries: one unbroken word, or more name than
    // the budget holds. Sit at the cap and let word-break/line-clamp take it
    // mid-word — estimating the line count from the run length rather than
    // always claiming the maximum, so a name that overshoots by a little
    // doesn't get a pill sized for one that overshoots by a lot.
    const wrapped = Math.min(Math.ceil(full / textMax), maxLines);
    shapes.push({ textW: textMax, lines: Math.max(2, wrapped) });
  }
  return shapes;
}
