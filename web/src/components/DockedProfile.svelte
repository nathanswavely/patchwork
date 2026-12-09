<script>
  /**
   * The docked profile (CONTEXT.md "Docked profile", docs/adr/094): a
   * patch's own profile, shown over the discovery surface a reader tapped
   * it from, so answering "what is that one?" does not spend their zoom
   * and pan.
   *
   * Two forms, and the room picks — the surface passes `form`, because it
   * is the one component that knows how much room it has:
   *
   *   sheet  — at the foot of a phone. Two heights and no third: at rest
   *            one height for every patch, showing the cover, the name
   *            and the relationship row, with whatever follows cut by the
   *            fold; pulled up, the whole thing, to just short of the top
   *            of the screen. The cut is the invitation: a sheet that
   *            ended cleanly at its buttons looked finished, and nothing
   *            said there was anything to pull up for.
   *   panel  — in the cards pane's slot, in the list's place. One height,
   *            no drag: that room already shows a surface and a list at
   *            once, and the profile takes the list's box rather than
   *            floating over it. The card the reader clicked grows into
   *            it (`origin`).
   *
   * Never modal. In the panel form the canvas behind stays live — hover
   * still previews, panning still pans — so no scrim, and Escape rather
   * than a click-behind closes it, since a pan that begins with a click
   * would otherwise dismiss what the reader is reading. The sheet has a
   * scrim (see "The scrim" below): light and untouchable at rest, so the
   * quilt behind still takes every tap, and full once the sheet is up.
   *
   * The sheet is one tall box translated down so only its head shows,
   * rather than a short box that grows. A transform animates for free and
   * a drag maps straight onto it; animating height would relayout the
   * profile on every frame of a pull.
   */
  import PatchProfileHead from './PatchProfileHead.svelte';
  import PatchProfileGlimpses from './PatchProfileGlimpses.svelte';
  import RemotePatch from '../pages/RemotePatch.svelte';
  import { X } from 'phosphor-svelte';
  import { prefersReducedMotion } from '../stores/viewport.svelte.js';

  let {
    slug = '',
    // Set when the tapped patch lives on another quilt: the container is
    // chosen by the room and its occupant by the address, so this one docks
    // a remote patch card (docs/adr/024, docs/adr/094 decision 7).
    host = null,
    // The quilt row the surface already has. It paints the first frame;
    // the head's own fetch completes it (docs/adr/094 decision 9).
    seed = null,
    form = 'sheet',
    // The rectangle the panel grows out of — the clicked card's, measured
    // by the surface before the list gave way. Null when there was no card
    // (a click on the canvas), and the panel simply arrives.
    origin = null,
    onClose = () => {},
    // The viewer's standing as the head reports it, for the surface's own
    // copy of this patch's row.
    onStanding = () => {},
  } = $props();

  let isSheet = $derived(form === 'sheet');

  // The sheet's two heights. The glimpses mount in both — at rest the
  // first one shows under the fold — but they only *fetch* once the sheet
  // is pulled up (or in the panel, which has no pull): a tap on the quilt
  // stays one request (docs/adr/094 decision 4).
  let expanded = $state(false);
  let loaded = $state(null);
  let glimpsesActive = $derived(!isSheet || expanded);

  // --- The resting height -----------------------------------------------
  // One height for every patch, set in CSS (`--dock-rest`) and never
  // measured from the content. It used to be measured — the head's foot
  // plus a peek — and the head holds the description, so a patch with a
  // long one asked for a resting height taller than the screen: the sheet
  // was translated past the top, its cover and name went off screen, and
  // the reader met the tail of the description with Follow somewhere above
  // it. A constant cannot do that. What makes a constant safe is the
  // sheet's order (PatchProfileHead's `sheet` layout): the relationship row
  // sits directly under the cover, ahead of the description, so the name
  // and the primary action are inside the resting height whatever the
  // patch wrote about itself.
  let sheetEl = $state(null);

  // The sheet slides in from the foot, so its first frame is drawn below
  // the screen and the next one at rest.
  let arrived = $state(false);
  $effect(() => {
    let id = requestAnimationFrame(() => {
      arrived = true;
      // With no transition to wait for (reduced motion) the sheet is
      // already at rest on the next frame.
      id = requestAnimationFrame(measureRest);
    });
    return () => cancelAnimationFrame(id);
  });

  // A new patch arrives in the same sheet (the surface replaces the address
  // rather than pushing one), so the height resets with it: a reader who
  // pulled one patch up has not asked to read the next one whole.
  $effect(() => {
    void slug;
    void host;
    expanded = false;
    dragY = 0;
  });

  // Back at rest the sheet shows the top of its content, never wherever
  // the reader had scrolled to while it was up: at rest nothing scrolls, so
  // an offset left behind would be a position they could not leave.
  $effect(() => {
    if (!expanded && scrollEl) scrollEl.scrollTop = 0;
  });

  // --- The pull ---------------------------------------------------------
  // Downward from full lands on the head; downward from the head dismisses,
  // which is the one pull that leaves. Upward from the head goes full and
  // stops there — a sheet that kept rising would promise a height it does
  // not have. Same third-of-the-way rule the docked card used, so a scroll
  // that starts on the handle by accident doesn't throw away what the
  // reader was about to read; a flick carries the sheet the way it was
  // thrown however short it was.
  //
  // A finger pulls from anywhere on the sheet, not only the handle — the
  // handle alone is a 72-pixel target, and a swipe that missed it used to
  // fall through to the page and move the quilt behind the sheet instead.
  // At rest every vertical stroke on the sheet is the pull. Pulled up, the
  // body scrolls, and a downward stroke that begins with the body at its
  // top is the pull again: the way back down that every map app has.
  // Touch events rather than pointer events for the finger, because only a
  // non-passive touchmove can claim a stroke from the scroller once the
  // browser has seen it begin; the handle keeps pointer events for a mouse.
  let dragY = $state(0);
  let dragFrom = null;
  let dragPulled = false;
  let dragMaxUp = 0;
  // The distance between the two heights and how much of the sheet shows
  // at rest, both as last measured: the scrim reads them during a pull.
  let travel = $state(1);
  let restVisible = $state(300);
  let lastY = 0;
  let lastT = 0;
  let velocity = 0;
  // When the last pull let go: the click a pull ends in is not a press.
  let pulledAt = 0;
  const FLICK = 0.5; // px per ms
  // How far a slow pull must travel before letting go commits to it.
  const REACH = 100;

  let scrollEl = $state(null);

  // Called only while the sheet is settled at rest: once it has slid in,
  // and again as a pull begins.
  function measureRest() {
    if (!sheetEl || expanded || dragY !== 0) return;
    const top = sheetEl.getBoundingClientRect().top;
    restVisible = Math.max(1, window.innerHeight - top);
    travel = Math.max(1, top - sheetEl.offsetTop);
  }

  function pullBegin(y) {
    dragFrom = y;
    dragY = 0;
    dragPulled = false;
    lastY = y;
    lastT = performance.now();
    velocity = 0;
    // How far the sheet travels between its two heights, measured from
    // where it is rather than computed from the resting height, which is a
    // CSS length with a safe-area inset in it.
    if (!expanded) measureRest();
    // At rest the sheet rises at most to its pulled-up height.
    dragMaxUp = travel;
  }

  function pullMove(y) {
    if (dragFrom === null) return;
    const dy = y - dragFrom;
    // Expanded: only downward. At rest: upward opens, downward dismisses.
    dragY = expanded ? Math.max(0, dy) : dy;
    if (!expanded && dragY < -dragMaxUp) dragY = -dragMaxUp;
    if (Math.abs(dragY) > 4) dragPulled = true;
    const now = performance.now();
    if (now > lastT) velocity = (y - lastY) / (now - lastT);
    lastY = y;
    lastT = now;
  }

  function dragEnd() {
    if (dragFrom === null) return;
    dragFrom = null;
    const moved = dragY;
    dragY = 0;
    if (dragPulled) pulledAt = performance.now();
    // A finger that stopped before letting go has not flicked anything.
    const flick = performance.now() - lastT < 80 ? velocity : 0;
    const reach = REACH;
    if (expanded) {
      if (moved > window.innerHeight / 4 || (moved > 0 && flick > FLICK)) expanded = false;
      return;
    }
    if (moved < -reach || (moved < 0 && flick < -FLICK)) expanded = true;
    else if (moved > reach || (moved > 0 && flick > FLICK)) onClose();
  }

  // The handle's pointer pull, for a mouse or a pen: a finger on the handle
  // is the sheet's touch pull like a finger anywhere else on it.
  function dragStart(e) {
    if (!isSheet || e.pointerType === 'touch') return;
    pullBegin(e.clientY);
    e.currentTarget.setPointerCapture(e.pointerId);
  }

  function dragMove(e) {
    if (e.pointerType === 'touch') return;
    pullMove(e.clientY);
  }

  function dragStop(e) {
    if (e.pointerType === 'touch') return;
    dragEnd();
  }

  // The finger's pull. Undecided until the stroke has a direction: a
  // sideways stroke is never the pull (a row of chips scrolls sideways),
  // and pulled up, an upward stroke or one that starts mid-scroll is the
  // body's own.
  let touch = null;
  $effect(() => {
    const el = sheetEl;
    if (!el || !isSheet) return;
    const onStart = (e) => {
      if (e.touches.length !== 1) { touch = null; return; }
      const t = e.touches[0];
      touch = { x: t.clientX, y: t.clientY, mode: 'pending' };
    };
    const onMove = (e) => {
      if (!touch) return;
      const t = e.touches[0];
      if (touch.mode === 'pending') {
        const dx = t.clientX - touch.x;
        const dy = t.clientY - touch.y;
        if (dx === 0 && dy === 0) return;
        // At rest the stroke waits for a few pixels before it has a
        // direction (the browser pans nothing meanwhile). Pulled up it is
        // decided at once, because a downward stroke at the top has to be
        // claimed before the browser starts rubber-banding the body.
        if (!expanded && Math.hypot(dx, dy) < 6) {
          if (e.cancelable) e.preventDefault();
          return;
        }
        if (Math.abs(dx) > Math.abs(dy)) {
          touch.mode = expanded ? 'native' : 'held';
        } else if (!expanded || (dy > 0 && (scrollEl?.scrollTop ?? 0) <= 0)) {
          touch.mode = 'pull';
          pullBegin(touch.y);
        } else {
          touch.mode = 'native';
        }
      }
      if (touch.mode === 'native') return;
      // At rest nothing on the sheet scrolls, so no stroke on it may reach
      // the page behind.
      if (e.cancelable) e.preventDefault();
      if (touch.mode === 'pull') pullMove(t.clientY);
    };
    const onEnd = () => {
      if (touch?.mode === 'pull') dragEnd();
      touch = null;
    };
    el.addEventListener('touchstart', onStart, { passive: true });
    el.addEventListener('touchmove', onMove, { passive: false });
    el.addEventListener('touchend', onEnd);
    el.addEventListener('touchcancel', onEnd);
    return () => {
      el.removeEventListener('touchstart', onStart);
      el.removeEventListener('touchmove', onMove);
      el.removeEventListener('touchend', onEnd);
      el.removeEventListener('touchcancel', onEnd);
    };
  });

  // A pull that ends on a link, a button or the cut-off content still ends
  // in a click there, and that click is not a press: a pull that fell short
  // would otherwise follow the link it started on, or act on what the
  // reader had just decided to keep.
  function swallowPullClick(e) {
    if (performance.now() - pulledAt < 400) {
      e.preventDefault();
      e.stopPropagation();
    }
  }

  // The handle is also a button — a drag is not a gesture every reader
  // has. A pull that ended on it never reaches here (swallowPullClick).
  function handlePress() {
    if (isSheet && !expanded) expanded = true;
    else if (isSheet) expanded = false;
  }

  // At rest a tap on the sheet — not on a link or a button on it — pulls
  // it up: the cut-off content is the thing the reader was reaching for.
  function restTap(e) {
    if (isSheet && !expanded && !e.target.closest('a, button')) expanded = true;
  }

  // A keyboard reaches what the fold hides: at rest the body does not
  // scroll, so focus landing below the fold would be focus on something
  // nobody can see (and the browser would scroll the clipped box to show
  // it, which is the part-way-down sheet this component exists to avoid).
  // The sheet goes up instead.
  function restFocus(e) {
    if (!isSheet || expanded) return;
    if (!e.target.matches?.(':focus-visible')) return;
    if (e.target.getBoundingClientRect().bottom > window.innerHeight) expanded = true;
  }

  // --- The scrim ----------------------------------------------------------
  // A patch's cover is its own fabric, any colours it chose, and laid
  // straight on the quilt it argued with the tiles around it. The scrim
  // sets the sheet apart from the quilt. Two strengths, following the
  // sheet's two heights:
  //
  //   at rest   — light, and it takes no touches (`pointer-events: none`):
  //               the quilt behind still pans, another patch can still be
  //               tapped, and a tap on bare canvas still dismisses.
  //   pulled up — full, and it takes them: the strip of quilt left above
  //               the sheet is a way back down, not a way to another patch.
  //
  // During a pull it follows the finger between the two, and fades out
  // with a sheet being pulled away.
  let lift = $derived(
    dragY === 0 ? (expanded ? 1 : 0)
      : expanded ? Math.max(0, 1 - dragY / travel)
      : Math.min(1, Math.max(0, -dragY / travel))
  );
  let stay = $derived(
    !arrived ? 0
      : !expanded && dragY > 0 ? Math.max(0, 1 - dragY / restVisible)
      : 1
  );

  // Escape closes the dock — unless a modal dialog is open above it, which
  // owns the key (a native <dialog> closes itself on Escape): the keydown
  // still reaches the window, so without this one Escape closed the join
  // sheet and the profile it was joining from together.
  function onKeydown(e) {
    if (e.key !== 'Escape') return;
    if (document.querySelector('dialog:modal')) return;
    onClose();
  }

  // --- Opening in the pane's slot ---------------------------------------
  // The card grows into the profile: the profile's box is first drawn at
  // the card's rectangle and animates to its own, so the reader's eye is
  // carried from the thing they clicked to the thing it became. Without a
  // card to grow from it arrives with a short fade. A transform on the
  // whole box, so nothing inside relayouts; skipped for a reader who asked
  // for less motion.
  $effect(() => {
    const el = sheetEl;
    const from = origin;
    if (!el || isSheet || typeof el.animate !== 'function') return;
    if (prefersReducedMotion()) return;
    const to = el.getBoundingClientRect();
    const easing = 'cubic-bezier(0.32, 0.72, 0, 1)';
    if (from && to.width > 0 && to.height > 0) {
      el.style.transformOrigin = 'top left';
      el.animate(
        [
          {
            transform: `translate(${from.left - to.left}px, ${from.top - to.top}px) scale(${from.width / to.width}, ${from.height / to.height})`,
            opacity: 0.4,
          },
          { transform: 'none', opacity: 1 },
        ],
        { duration: 260, easing },
      );
    } else {
      el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 160, easing });
    }
  });

  // What a screen reader calls this region: the patch's own name, which the
  // seed carries and the slug backs up. A label naming the *kind* of thing
  // ("Patch") would be a new string in the copy ledger — words a person has
  // to own — to say less than the name does, and the head's own <h1> is
  // already the name a sighted reader sees.
  let regionName = $derived(seed?.name || slug);

  // Where the sheet sits: fully up, or down by everything but its resting
  // height. While a finger is on it, wherever the finger says.
  let restOffset = $derived(arrived ? 'calc(100% - var(--dock-rest))' : '100%');
  let offset = $derived(
    !isSheet ? '0px'
      : dragY !== 0 ? `calc(${expanded ? '0px' : restOffset} + ${dragY}px)`
      : expanded ? '0px' : restOffset
  );
</script>

<svelte:window onkeydown={onKeydown} />

{#if isSheet}
  <!-- A sibling of the sheet, not a child: the sheet is transformed, and a
       fixed box inside a transformed one is fixed to it, not the screen. -->
  <!-- svelte-ignore a11y_no_static_element_interactions a11y_click_events_have_key_events -->
  <div
    class="dock-scrim"
    class:active={expanded}
    class:dragging={dragY !== 0}
    style="--dock-lift: {lift}; --dock-stay: {stay}"
    aria-hidden="true"
    onclick={() => { expanded = false; }}
  ></div>
{/if}

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section
  bind:this={sheetEl}
  class="dock"
  class:sheet={isSheet}
  class:panel={!isSheet}
  class:expanded
  class:dragging={dragY !== 0}
  style="--dock-y: {offset}"
  aria-label={regionName}
  onclickcapture={swallowPullClick}
  ontransitionend={(e) => { if (e.target === sheetEl) measureRest(); }}
>
  {#if isSheet}
    <!-- The handle: the pull's target, and at full screen one of only
         three ways out (the dismiss and the browser's back are the others
         — nothing of the surface is left to tap). -->
    <button
      class="dock-handle"
      onpointerdown={dragStart}
      onpointermove={dragMove}
      onpointerup={dragStop}
      onpointercancel={dragStop}
      onclick={handlePress}
      aria-label={expanded ? 'Collapse' : 'Expand'}
      aria-expanded={expanded}
    ></button>
  {/if}

  <button class="dock-dismiss" onclick={onClose} aria-label="Dismiss">
    <X size={16} weight="bold" />
  </button>

  <!-- svelte-ignore a11y_no_static_element_interactions a11y_click_events_have_key_events -->
  <div
    bind:this={scrollEl}
    class="dock-scroll lt-scroll-thin"
    class:scrollable={glimpsesActive}
    onclick={restTap}
    onfocusin={restFocus}
  >
    {#if host}
      <!-- Another quilt's patch: read-only, and every act on it a doorway
           (docs/adr/024). It has no glimpses to defer, so both heights
           hold the whole card. -->
      <RemotePatch {host} {slug} />
    {:else}
      <div class="dock-head">
        <PatchProfileHead
          {slug}
          {seed}
          layout={isSheet ? 'sheet' : 'docked'}
          onToQuilt={onClose}
          onLoaded={(state) => { loaded = state; }}
          {onStanding}
        />
      </div>
      <!-- The gap between the head and the first glimpse's rule is the
           container's (PatchProfileHead ends where its content does), so it
           is set here, the way the page sets its own. -->
      <div class="dock-glimpses">
          <PatchProfileGlimpses
            {slug}
            active={glimpsesActive}
            node={loaded?.node ?? null}
            isMember={loaded?.isMember ?? false}
            isAdmin={loaded?.isAdmin ?? false}
            isUnclaimed={loaded?.isUnclaimed ?? false}
            isBanned={loaded?.isBanned ?? false}
            membershipRole={loaded?.membershipRole ?? ''}
            followerPermissions={loaded?.followerPermissions ?? null}
            liningStatus={loaded?.liningStatus ?? ''}
          />
      </div>
    {/if}
  </div>
</section>

<style>
  .dock {
    background: var(--color-surface);
    color: var(--color-text);
    display: flex;
    flex-direction: column;
    min-height: 0;
  }

  /* ---- The sheet: a phone's foot ------------------------------------- */
  /* One tall box translated down to show only its head. Out at the root
     rather than inside the quilt pane, which is its own stacking context
     at z-index 0 — the lesson docs/adr/078 recorded when the filter button
     ended up on the card's description. */
  .dock.sheet {
    position: fixed;
    left: 0;
    right: 0;
    /* Pulled up it stops short of the top of the screen: the strip left
       above it keeps the sheet a sheet (the scrimmed quilt is still there,
       and a tap on it brings the sheet back down) and keeps the cover's
       corner buttons out from under a notch or a status bar. */
    --dock-top: max(44px, calc(env(safe-area-inset-top, 0px) + 12px));
    /* The resting height: the same on every patch. 300px holds the cover,
       the relationship row under it and a cut-off line or two of what
       follows; on a short screen (a phone on its side) it gives way so the
       surface behind is never covered whole. The home indicator's inset is
       added, not absorbed: the row keeps its place above it. */
    --dock-rest: calc(min(300px, 60%) + env(safe-area-inset-bottom, 0px));
    top: var(--dock-top);
    height: calc(100vh - var(--dock-top));
    height: calc(100dvh - var(--dock-top));
    /* Over the canvas and its floating buttons (20), the rail (55) and the
       bar (60): it is the answer to the tap that is still on screen. */
    z-index: 65;
    border-radius: 14px 14px 0 0;
    /* The head's cover bleeds to the sheet's edges (PatchProfileHead's
       sheet layout), and the sheet's corners are what clip it. */
    overflow: hidden;
    box-shadow: 0 -4px 24px var(--color-shadow);
    transform: translateY(var(--dock-y));
    transition: transform 220ms cubic-bezier(0.32, 0.72, 0, 1);
  }

  /* At rest the whole sheet is the pull, so the browser is told up front
     that no stroke on it pans anything — the page behind included. Pulled
     up, the body scrolls as it always did and the touch handlers claim the
     downward stroke that starts at its top. */
  .dock.sheet:not(.expanded) {
    touch-action: none;
  }

  /* A finger's sheet follows the finger, without a transition chasing it. */
  .dock.sheet.dragging {
    transition: none;
  }

  @media (prefers-reduced-motion: reduce) {
    .dock.sheet { transition: none; }
  }

  /* ---- The scrim behind a sheet --------------------------------------- */
  /* Just under the sheet (65) and over everything the sheet is over. Its
     strength is one number between the resting share and 1, following the
     sheet's lift; `--dock-stay` fades it with a sheet that is arriving or
     being pulled away. */
  .dock-scrim {
    /* How much of the full scrim shows at rest. Light enough that the
       quilt is still plainly the quilt and its badges still read. */
    --dock-scrim-rest: 0.4;
    position: fixed;
    inset: 0;
    z-index: 64;
    background: var(--color-fabric-scrim);
    opacity: calc((var(--dock-scrim-rest) + (1 - var(--dock-scrim-rest)) * var(--dock-lift)) * var(--dock-stay));
    transition: opacity 220ms cubic-bezier(0.32, 0.72, 0, 1);
    /* At rest the quilt behind is live: every touch goes through. */
    pointer-events: none;
  }

  /* Pulled up, the strip above the sheet is the way back down, and a
     stroke on it moves nothing behind. */
  .dock-scrim.active {
    pointer-events: auto;
    touch-action: none;
  }

  .dock-scrim.dragging {
    transition: none;
  }

  @media (prefers-reduced-motion: reduce) {
    .dock-scrim { transition: none; }
  }

  /* The handle lies over the cover, where a thumb arrives, rather than in a
     band above it: the band kept the cover off the sheet's own corners. It
     is sized to its hit area, not to the bar it draws, and centred rather
     than full width so the cover's own corners — dismiss on the left,
     Settings and the overflow on the right — stay pressable under it. Out
     of the flow, so nothing under it moves. */
  .dock-handle {
    position: absolute;
    top: 0;
    left: 50%;
    transform: translateX(-50%);
    z-index: 3;
    width: 72px;
    height: 24px;
    padding: 0;
    border: none;
    background: none;
    cursor: grab;
    touch-action: none;
  }

  /* Filled and shadowed like the dismiss beside it, not glass: the bar lies
     on the patch's own fabric, which is any colour a patch chose, and a
     translucent one disappears on half of them. */
  .dock-handle::after {
    content: '';
    display: block;
    width: 36px;
    height: 4px;
    margin: 8px auto 0;
    border-radius: 999px;
    background: var(--color-surface);
    box-shadow: 0 1px 3px var(--color-shadow);
    opacity: 0.9;
  }

  /* ---- The panel: the cards pane's slot ------------------------------ */
  /* A card where the list was. The pane is transparent and the cards float
     over the canvas, so the profile is a card too: the list's own margins
     (hung from the 56px line the rail's card hangs from),
     a surface, an edge and the cards' shadow. It fills the pane's height
     and scrolls inside itself, the way the list did. The canvas's inset is
     unchanged and nothing reflows behind it: the marker the reader clicked
     stays where they clicked it. */
  .dock.panel {
    position: relative;
    flex: 1;
    min-height: 0;
    margin: 0 16px 16px;
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 2px 10px var(--color-shadow);
    /* The head's cover bleeds to the card's edges; the corners clip it. */
    overflow: hidden;
  }

  /* Top-LEFT, in both forms: the cover's top-right corner is spoken for by
     Settings and the overflow, and a dismiss landing on the overflow is the
     collision docs/adr/078 recorded once already. The rects overlapped by
     six pixels on a sheet — invisible in a screenshot, and enough to eat
     the press. */
  .dock-dismiss {
    position: absolute;
    top: 10px;
    left: 10px;
    z-index: 2;
    display: flex;
    align-items: center;
    justify-content: center;
    width: 30px;
    height: 30px;
    padding: 0;
    border: none;
    border-radius: 999px;
    background: var(--color-glass);
    backdrop-filter: blur(8px);
    -webkit-backdrop-filter: blur(8px);
    color: var(--color-text);
    cursor: pointer;
    opacity: 0.85;
  }

  .dock-dismiss:hover {
    opacity: 1;
  }

  .dock-scroll {
    flex: 1;
    min-height: 0;
    overflow: hidden;
    padding: 0 var(--pw-gutter);
  }

  /* Only a sheet pulled up scrolls. At rest what shows below the row is
     cut by the fold and reached by the pull, and a scrollable rest state
     would swallow the pull. */
  .dock-scroll.scrollable {
    overflow-y: auto;
    overscroll-behavior: contain;
    -webkit-overflow-scrolling: touch;
    padding-bottom: calc(2rem + env(safe-area-inset-bottom, 0px));
  }

  /* No top gap in either form: the cover starts at the box's own top edge,
     with the dismiss (and on a sheet the handle) over it. */
  .dock-head {
    padding-top: 0;
  }

  .dock-glimpses {
    margin-top: 1.5rem;
  }

  /* At rest the sheet covers the tab bar, and the resting height adds the
     home indicator's inset to itself (--dock-rest), so the relationship row
     stays where it is on a phone that has one. */
</style>
