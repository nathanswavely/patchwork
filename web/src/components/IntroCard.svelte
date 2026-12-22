<script>
  /**
   * Intro card (CONTEXT.md "Intro card", docs/adr/040): the one-line strip
   * a signed-out visitor meets on their first landing anywhere but the
   * quilt, which has the walkthrough. Mounted once in SocialShell so it
   * follows every discovery route.
   *
   * Corner-overlaid, never blocking. Dismissed once, gone forever
   * (lib/introCard.js); the sidebar's "What is Patchwork?" entry remains as
   * the standing path to the About page.
   */
  import { navigate } from '../stores/router.svelte.js';
  import { isLoggedIn, isAuthChecked } from '../stores/auth.svelte.js';
  import { getInstanceName } from '../stores/quilt.svelte.js';
  import { isIntroDismissed, dismissIntro } from '../lib/introCard.js';

  let { routeName = 'home' } = $props();

  // The map floats its Quilt/Map/List pill over the foot of the screen on
  // mobile, so the strip has further to rise there.
  const CANVAS_ROUTES = new Set(['map', 'mapMy']);
  // No strip where its own destination renders, and none on the quilt,
  // which has the walkthrough (CONTEXT.md "Quilt walkthrough").
  const SUPPRESSED_ROUTES = new Set(['about', 'lining', 'label', 'legalDoc', 'home', 'homeMy']);

  let dismissed = $state(isIntroDismissed());
  let instanceName = $derived(getInstanceName());
  let visible = $derived(
    isAuthChecked() && !isLoggedIn() && !dismissed &&
    !SUPPRESSED_ROUTES.has(routeName)
  );

  // The card floats over the foot of the screen on mobile, so the shell has
  // to leave room for it or it lands on whatever sits at the bottom of a
  // short page — on discovery mode, its primary button. The contract is that
  // this card may overlap dismissible content and never a control
  // (CONTEXT.md), so publish the measured height and let the shell pad by it.
  // Measured rather than assumed: the heading wraps to two lines or three
  // depending on the quilt's name, and a guessed number would be wrong for
  // every instance but this one.
  let cardEl = $state(null);
  $effect(() => {
    const root = document.body;
    if (!visible || !cardEl) {
      root.style.removeProperty('--intro-card-h');
      return;
    }
    const publish = () => {
      // How much of the foot the card occupies, offset included — not just
      // its own height. The shell pads by this, and padding by the height
      // alone would leave the card's own gap uncovered.
      const fromBottom = window.innerHeight - cardEl.getBoundingClientRect().top;
      root.style.setProperty('--intro-card-h', `${Math.max(0, Math.ceil(fromBottom))}px`);
    };
    publish();
    const ro = new ResizeObserver(publish);
    ro.observe(cardEl);
    window.addEventListener('resize', publish);
    return () => {
      ro.disconnect();
      window.removeEventListener('resize', publish);
      root.style.removeProperty('--intro-card-h');
    };
  });

  function dismiss() {
    dismissed = true;
    dismissIntro();
  }

  function goAbout(e) {
    e.preventDefault();
    navigate('/about');
  }
</script>

{#if visible}
  <div class="intro-card compact" class:canvas={CANVAS_ROUTES.has(routeName)} bind:this={cardEl}>
    <span class="intro-line">{instanceName} is a quilt of the communities around you.</span>
    <a href="/about" class="intro-about" onclick={goAbout}>What is Patchwork?</a>
    <button class="intro-dismiss" onclick={dismiss} aria-label="Dismiss">&times;</button>
  </div>
{/if}

<style>
  /* Overlay, never a modal — no backdrop, nothing beneath it is inert.
     Sits below the global bar (z-index 60) and above the sidebar rail
     (55), matching the label/filter sheets' layer. Both variants share one
     placement: the bottom-left corner, clear of the results pane, the
     Quilt/Map toggle, and the bottom-right corner (Label overlay, FABs,
     toasts). It may overlap dismissible content, never a control.

     The compact strip used to centre itself just under the global bar,
     which is empty space over a canvas and exactly where a page surface
     puts its heading — it covered 22px of every 30px <h1> on the events
     list and discovery mode. One corner for both variants is what
     CONTEXT.md already promises ("overlaid on a corner of the surface,
     never covering it"), and it is one rule rather than a margin every
     future page surface has to remember to leave. */
  .intro-card {
    position: fixed;
    z-index: 56;
    max-width: 320px;
    padding: 16px 18px;
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius);
    box-shadow: 0 8px 24px var(--color-shadow);
  }

  .intro-card {
    left: 16px;
    bottom: 16px;
  }

  .intro-card.compact .intro-dismiss {
    position: absolute;
    top: 50%;
    right: 8px;
    transform: translateY(-50%);
    border: none;
    background: none;
    color: var(--color-text-muted);
    font-size: 1.1rem;
    line-height: 1;
    cursor: pointer;
    padding: 4px;
    opacity: 0.7;
  }

  .intro-card.compact .intro-dismiss:hover {
    opacity: 1;
  }

  .intro-about {
    font-size: 0.85rem;
    font-weight: 600;
    color: var(--color-primary);
    text-decoration: none;
  }

  .intro-about:hover {
    text-decoration: underline;
  }

  /* Compact: one line, wraps to fit content instead of the full card's
     fixed measure — deep links never compete with the card for space. */
  .intro-card.compact {
    display: flex;
    align-items: center;
    gap: 10px;
    max-width: min(92vw, 420px);
    padding: 10px 34px 10px 14px;
  }

  .intro-card.compact .intro-line {
    font-size: 0.82rem;
    font-weight: 600;
  }

  .intro-card.compact .intro-about {
    font-size: 0.82rem;
    white-space: nowrap;
  }

  /* Mobile: full width, and at the foot rather than under the bar. Under
     the bar is where a page surface puts its heading — the card covered the
     whole of it and the first row of controls beneath it — and the top is
     also where the canvas views keep their Quilt/Map/List pill, which is a
     control the card must never sit on.

     The offset clears the sidebar rail, which is a bottom tab bar at this
     width. It comes from app.css (`--lt-chrome-bottom`, the bar's footprint, plus
     the canvas row's gap) precisely so every surface that floats something
     over the foot of the screen reads one number instead of guessing it.

     768px, not 640px, because that is where SocialShell turns the rail into
     that tab bar — and the two have to agree. They did not: between 641 and
     768 the card kept its desktop bottom-left placement while the rail had
     already become a bar beneath it, so the card sat on 35px of it. A card
     that may never cover a control cannot own a breakpoint the control does
     not share. */
  @media (max-width: 768px) {
    .intro-card {
      left: 12px;
      right: 12px;
      top: auto;
      /* app.css's standing offset for anything floating above the mobile tab
         bar, safe-area included — the same one the canvas chrome uses. */
      bottom: var(--pw-canvas-chrome-bottom, 12px);
      max-width: none;
    }

    /* On a canvas the Quilt/Map/List pill is already sitting at that offset,
       and a control is the one thing this card may never cover (CONTEXT.md).
       36px pill plus the same 12px gap it keeps from everything else. */
    .intro-card.canvas {
      bottom: calc(var(--pw-canvas-chrome-bottom, 12px) + 48px);
    }
  }
</style>
