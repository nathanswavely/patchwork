/**
 * Where a position in a textarea's text is drawn.
 *
 * A textarea says where its caret is as an index and never as a place, so
 * the only way to find the place is to lay the same text out again in an
 * element that can be measured: a hidden copy with the textarea's width,
 * font, padding and wrapping, holding the text up to the position and then
 * a marker. Returns `{ top, left, height }` in pixels from the top-left of
 * the textarea's border box, as if it were not scrolled; take
 * `scrollTop`/`scrollLeft` off to get what is on screen. `height` is the
 * height of the line the position is on.
 */

// What decides where text wraps and how tall a line is.
const COPIED = [
  'boxSizing', 'width', 'overflowX', 'overflowY',
  'borderTopWidth', 'borderRightWidth', 'borderBottomWidth', 'borderLeftWidth',
  'paddingTop', 'paddingRight', 'paddingBottom', 'paddingLeft',
  'fontStyle', 'fontVariant', 'fontWeight', 'fontStretch', 'fontSize', 'fontFamily',
  'fontFeatureSettings', 'fontKerning', 'lineHeight', 'letterSpacing', 'wordSpacing',
  'textAlign', 'textTransform', 'textIndent', 'tabSize', 'direction',
];

export function caretPlace(textarea, position) {
  const doc = textarea.ownerDocument;
  const style = doc.defaultView.getComputedStyle(textarea);
  const mirror = doc.createElement('div');
  for (const prop of COPIED) mirror.style[prop] = style[prop];
  mirror.style.position = 'absolute';
  mirror.style.visibility = 'hidden';
  mirror.style.top = '0';
  mirror.style.left = '-9999px';
  mirror.style.height = 'auto';
  mirror.style.whiteSpace = 'pre-wrap';
  mirror.style.overflowWrap = 'break-word';
  mirror.style.borderStyle = 'solid';
  // A textarea with a scrollbar wraps in a narrower box; the copy must too.
  if (textarea.scrollHeight > textarea.clientHeight) mirror.style.overflowY = 'scroll';

  mirror.textContent = textarea.value.slice(0, position);
  const marker = doc.createElement('span');
  // The rest of the text, so the marker wraps where the real word does.
  marker.textContent = textarea.value.slice(position) || '.';
  mirror.appendChild(marker);
  doc.body.appendChild(mirror);

  const lineHeight = parseFloat(style.lineHeight);
  const place = {
    top: marker.offsetTop,
    left: marker.offsetLeft,
    height: Number.isFinite(lineHeight) ? lineHeight : parseFloat(style.fontSize) * 1.2,
  };
  doc.body.removeChild(mirror);
  return place;
}
