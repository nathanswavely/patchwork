/**
 * Whether the on-screen keyboard is up, and a watcher that says so on <html>.
 *
 * A phone's keyboard does not resize the page. It covers the bottom of it:
 * the layout viewport keeps its height and only the visual viewport shrinks.
 * iOS Safari then scrolls the layout viewport to keep the focused field in
 * view, and a `position: fixed; bottom: 0` bar goes with it, so the bottom
 * tab bar ends up floating in the middle of the form, above the keyboard and
 * the address bar. Nothing in CSS pins a bar under the keyboard there, so the
 * bar stands down while somebody is typing and comes back when they stop,
 * which is what it would look like if it had stayed put.
 */

/** A keyboard is far taller than this; a collapsing address bar is not. */
const KEYBOARD_MIN_PX = 120;

/**
 * @param {{layoutHeight: number, visualHeight: number, scale?: number, editing: boolean}} m
 *   layoutHeight is window.innerHeight; visualHeight and scale are the visual
 *   viewport's; editing is whether focus is in something that takes typing.
 */
export function keyboardIsOpen({ layoutHeight, visualHeight, scale = 1, editing }) {
  if (!editing) return false;
  // A pinch zoom shrinks the visual viewport too; scale undoes it.
  return layoutHeight - visualHeight * scale > KEYBOARD_MIN_PX;
}

/** Whether an element is one a keyboard types into. */
export function takesTyping(el) {
  if (!el) return false;
  if (el.isContentEditable) return true;
  const tag = el.tagName;
  if (tag === 'TEXTAREA') return true;
  if (tag !== 'INPUT') return false;
  const type = (el.getAttribute('type') || 'text').toLowerCase();
  return !['button', 'checkbox', 'color', 'file', 'hidden', 'image', 'radio', 'range', 'reset', 'submit'].includes(type);
}

/**
 * Set `data-keyboard="open"` on <html> while the keyboard is up.
 * Returns a cleanup function; call it on component teardown.
 */
export function watchKeyboard() {
  const vv = typeof window !== 'undefined' ? window.visualViewport : null;
  if (!vv) return () => {};
  const root = document.documentElement;
  const update = () => {
    const open = keyboardIsOpen({
      layoutHeight: window.innerHeight,
      visualHeight: vv.height,
      scale: vv.scale,
      editing: takesTyping(document.activeElement),
    });
    if (open) root.dataset.keyboard = 'open';
    else delete root.dataset.keyboard;
  };
  vv.addEventListener('resize', update);
  document.addEventListener('focusin', update);
  document.addEventListener('focusout', update);
  update();
  return () => {
    vv.removeEventListener('resize', update);
    document.removeEventListener('focusin', update);
    document.removeEventListener('focusout', update);
    delete root.dataset.keyboard;
  };
}
