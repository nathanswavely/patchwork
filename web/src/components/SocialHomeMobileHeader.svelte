<script>
  import { navigate } from '../stores/router.svelte.js';

  let {
    dockedSlug = null,
    dockForm = 'panel',
    mobileView = $bindable('main'),
    showMap = false,
    mapEnabled = true,
    quiltPath = '/',
    mapPath = '/map',
  } = $props();
</script>

<!-- Mobile header: view toggle floating below the global bar (the bar
     already carries the scope switcher on mobile) -->
<!-- One temporary overlay at a time: the view pill steps aside while a
     card is docked over the same corner of the screen. -->
<div class="mobile-header" class:hidden={!!dockedSlug && dockForm === 'sheet'}>
  <div class="mobile-pill-toggle">
    <button class="pill-option" class:active={mobileView === 'main' && !showMap} onclick={() => { if (showMap) navigate(quiltPath); mobileView = 'main'; }}>Quilt</button>
    {#if mapEnabled}
      <button class="pill-option" class:active={mobileView === 'main' && showMap} onclick={() => { if (!showMap) navigate(mapPath); mobileView = 'main'; }}>Map</button>
    {/if}
    <button class="pill-option" class:active={mobileView === 'list'} onclick={() => mobileView = 'list'}>List</button>
  </div>
</div>

<style>
  /* ================================================================
     MOBILE HEADER — hidden on desktop/tablet, shown on mobile
     ================================================================ */
  .mobile-header {
    display: none;
  }

  .mobile-header.hidden {
    display: none;
  }

  @media (max-width: 768px) {
    /* View toggle floats just above the bottom nav bar, in thumb reach.
       pointer-events pass through around the pill so the canvas stays
       pannable.

       FIXED, not absolute, and sharing --pw-canvas-chrome-bottom with the
       info and filter buttons in SocialShell: the three are one floating
       row and must measure from the same box. Absolute inside the 100dvh
       .social-home agreed with those fixed buttons in a narrowed desktop
       window and sat about a safe-area's height above them on an iPhone,
       where the box a fixed element resolves against and the one 100dvh
       sizes are not reliably the same. Same offset was never enough. */
    .mobile-header {
      display: flex;
      justify-content: center;
      position: fixed;
      bottom: var(--pw-canvas-chrome-bottom);
      left: 0;
      right: 0;
      padding: 0 16px;
      z-index: 20;
      pointer-events: none;
    }

    /* 4px padding + a 28px option = 36px, the height of the info and
       filter buttons it sits between. Pinned rather than left to the
       button's default line box, so the row stays level. */
    .mobile-pill-toggle {
      display: flex;
      align-items: center;
      height: 36px;
      box-sizing: border-box;
      pointer-events: auto;
      background: var(--color-glass);
      backdrop-filter: blur(16px);
      -webkit-backdrop-filter: blur(16px);
      border-radius: 999px;
      padding: 4px;
      box-shadow: 0 2px 12px var(--color-shadow);
    }

    .pill-option {
      display: flex;
      align-items: center;
      height: 28px;
      padding: 0 16px;
      border: none;
      background: none;
      border-radius: 999px;
      font-size: 0.82rem;
      font-weight: 600;
      color: var(--color-text-muted);
      cursor: pointer;
      transition: background 150ms ease, color 150ms ease;
    }

    .pill-option.active {
      background: var(--color-surface);
      color: var(--color-text);
      box-shadow: 0 1px 3px var(--color-shadow);
    }
  }
</style>
