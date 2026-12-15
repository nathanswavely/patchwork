// ?quiltx=scroll — a prototype: a one-finger pan is the browser's own scroll.
//
// Today a pan rewrites the zoom group's transform on every frame, and the
// browser answers each write by repainting the whole quilt and sorting it
// into layers again on the main thread. Measured on the live quilt with the
// CPU slowed four times, that was 2.9 s of main-thread work in a 4.3 s
// gesture; a native scroll of the same picture was 0.1 s, because the
// compositor moves an already painted picture and runs no page code at all.
// Inside an in-app browser, where the page shares its main thread with the
// host's own scripts, that is the difference between choppy and smooth.
//
// So in this mode the canvas container is a scroll container. The svg is
// sized to the quilt at the current zoom plus a viewport of room on every
// side, and the zoom group's transform changes only when the scale does.
// d3's zoom is bound to the container rather than the svg, which keeps its
// coordinates in the viewport: its transform is still the one every reader
// of `currentTransform` expects (screen = t.x + world × t.k), and the scroll
// position is how the translate part is shown. d3 keeps the two-finger
// pinch, ctrl+wheel (a trackpad pinch) and a mouse drag; one finger and a
// plain wheel scroll.
//
// A two-finger pinch does not touch the svg while it runs. Rescaling the zoom
// group makes the browser lay out every element of the quilt again, and d3
// reads each finger's position in a way that forces that layout on every
// touch event: on the live quilt that was most of a pinch's main-thread time.
// So the pinch is previewed as a CSS transform on the svg element (the
// picture already painted, scaled on the compositor) and committed once, when
// the fingers lift. It looks a little soft until then.
//
// The name badges move into the scroll container, in a layer anchored at
// the scroll position of the last pass, so they scroll with the quilt on the
// compositor too. They are placed again a few times a second while a scroll
// runs and once when it stops.

import { zoomIdentity } from 'd3';

const STYLE_ID = 'qx-scroll-style';
const CSS = `
.qx-scroll { overflow: scroll !important; touch-action: pan-x pan-y !important;
  overscroll-behavior: none; scrollbar-width: none; }
.qx-scroll::-webkit-scrollbar { display: none; }
.qx-scroll.qx-pinch { overflow: hidden !important; }
.qx-scroll .patch-label { touch-action: pan-x pan-y !important; }
`;

/** How often the badges are placed again while a scroll runs. */
const LABEL_EVERY_MS = 120;
/** A scroll this long without a scroll event has ended. */
const SETTLE_MS = 160;

export function createScrollPan(container, labelsEl, { onScrolled }) {
  if (!document.getElementById(STYLE_ID)) {
    const style = document.createElement('style');
    style.id = STYLE_ID;
    style.textContent = CSS;
    document.head.appendChild(style);
  }
  container.classList.add('qx-scroll');
  if (labelsEl.parentNode !== container) container.appendChild(labelsEl);
  Object.assign(labelsEl.style, { right: 'auto', bottom: 'auto', overflow: 'visible' });

  let svg = null, zoomG = null, bounds = null;
  let k = 0, ox = 0, oy = 0;
  let sx0 = 0, sy0 = 0; // the scroll position apply() last set: a pinch holds the scroll still
  let expected = null; // apply()'s own scroll, told apart from the reader's
  let labelTimer = null, settleTimer = null, scrolling = false;
  let preview = null; // the transform a pinch has reached, shown by CSS until commit()

  function anchorLabels(sx, sy, vw, vh) {
    Object.assign(labelsEl.style, {
      left: `${sx}px`, top: `${sy}px`, width: `${vw}px`, height: `${vh}px`,
    });
  }

  function current() {
    return zoomIdentity.translate(ox - container.scrollLeft, oy - container.scrollTop).scale(k);
  }

  function sync() {
    clearTimeout(labelTimer);
    labelTimer = null;
    if (!svg) return;
    sx0 = container.scrollLeft;
    sy0 = container.scrollTop;
    const t = current();
    container.__zoom = t; // d3's own state, so the next pinch starts here
    anchorLabels(container.scrollLeft, container.scrollTop, container.clientWidth, container.clientHeight);
    onScrolled(t);
  }

  function settle() {
    sync();
    scrolling = false;
    labelsEl.style.removeProperty('--lt-layer-backdrop');
  }

  container.addEventListener('scroll', () => {
    if (!svg) return;
    // Read the position only to tell apply()'s own scroll from the reader's:
    // a read here lays the page out on the spot whenever anything is dirty.
    if (expected) {
      const sx = container.scrollLeft, sy = container.scrollTop;
      if (Math.abs(sx - expected[0]) <= 1 && Math.abs(sy - expected[1]) <= 1) return;
      expected = null;
    }
    if (!scrolling) {
      scrolling = true;
      // The badges' blur stands down while the quilt moves under them, as it
      // does for a d3 gesture: a blur over a moving picture is redone every frame.
      labelsEl.style.setProperty('--lt-layer-backdrop', 'none');
    }
    if (!labelTimer) labelTimer = setTimeout(sync, LABEL_EVERY_MS);
    clearTimeout(settleTimer);
    settleTimer = setTimeout(settle, SETTLE_MS);
  }, { passive: true });

  // A second finger is a pinch, which d3 runs: stop the native scroll for the
  // rest of the touch sequence, or both would move the quilt at once.
  // Captured, so it runs before d3's own touchstart: d3 starts the pinch from
  // its stored transform, which has to be where the scroll actually is.
  const pinch = (event) => {
    const was = container.classList.contains('qx-pinch');
    const now = event.touches.length >= 2 || (was && event.type !== 'touchstart' && event.touches.length > 0);
    if (now && !was) sync();
    container.classList.toggle('qx-pinch', now);
  };
  container.addEventListener('touchstart', pinch, { passive: true, capture: true });
  container.addEventListener('touchend', pinch, { passive: true, capture: true });
  container.addEventListener('touchcancel', pinch, { passive: true, capture: true });

  /** Scale the painted svg on the compositor to show `t`, leaving its contents alone. */
  function showPreview(t) {
    const a = t.k / k;
    const cx = t.x - ox * a + sx0, cy = t.y - oy * a + sy0;
    svg.style.transformOrigin = '0 0';
    svg.style.transform = `translate(${cx}px, ${cy}px) scale(${a})`;
    preview = t;
  }

  function clearPreview() {
    if (!svg || !svg.style.transform) return;
    svg.style.transform = '';
  }

  return {
    container,

    get previewing() { return preview !== null; },

    /** At the end of a d3 gesture: make a previewed pinch real. Returns true if it rescaled. */
    commit() {
      if (!preview) return false;
      const t = preview;
      preview = null;
      this.apply(t);
      return true;
    },

    /** A new svg from buildLayout; bounds are the quilt's box in zoom-group units. */
    attach(svgNode, zoomGNode, quiltBounds) {
      svg = svgNode;
      svg.style.willChange = 'transform'; // its own layer, so a pinch preview scales a picture
      preview = null;
      zoomG = zoomGNode;
      bounds = quiltBounds;
      k = 0;
      expected = null;
    },

    /** d3's filter: which events d3 handles rather than the browser's scroll. */
    allows(event) {
      if (event.type === 'wheel') return event.ctrlKey;
      if (event.type === 'touchstart') return event.touches.length >= 2;
      return true;
    },

    /**
     * Show a viewport transform: resize and rescale only when the scale (or
     * the viewport) moved, and express the translate as a scroll position.
     * Returns the transform actually shown, which differs from `t` only where
     * it would have scrolled past the room around the quilt.
     */
    apply(t) {
      if (!svg) return t;
      if (k && container.classList.contains('qx-pinch')) {
        showPreview(t);
        container.__zoom = t;
        return t;
      }
      clearPreview();
      preview = null;
      const vw = container.clientWidth, vh = container.clientHeight;
      const W = Math.ceil(bounds.w * t.k + 2 * vw);
      const H = Math.ceil(bounds.h * t.k + 2 * vh);
      const nox = vw - bounds.x * t.k, noy = vh - bounds.y * t.k;
      if (t.k !== k || nox !== ox || noy !== oy
          || svg.getAttribute('width') !== String(W) || svg.getAttribute('height') !== String(H)) {
        svg.setAttribute('width', W);
        svg.setAttribute('height', H);
        zoomG.setAttribute('transform', `translate(${nox},${noy}) scale(${t.k})`);
        k = t.k;
        ox = nox;
        oy = noy;
      }
      const sx = Math.round(Math.max(0, Math.min(W - vw, ox - t.x)));
      const sy = Math.round(Math.max(0, Math.min(H - vh, oy - t.y)));
      expected = [sx, sy];
      sx0 = sx;
      sy0 = sy;
      container.scrollLeft = sx;
      container.scrollTop = sy;
      anchorLabels(sx, sy, vw, vh);
      const shown = zoomIdentity.translate(ox - sx, oy - sy).scale(k);
      container.__zoom = shown;
      return shown;
    },
  };
}
